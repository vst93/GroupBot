package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"groupbot/internal/contextengine"
	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

type execution struct {
	cancel           context.CancelFunc
	sessionID        string
	agentID, groupID string
}

// Service owns execution lifetime independently of HTTP clients.
type Limits struct{ PerAgent, PerGroup int }
type Service struct {
	limits                         Limits
	Store                          *storage.Store
	runtime                        runtime.Runtime
	maxConcurrent, maxContextBytes int
	ctx                            context.Context
	cancel                         context.CancelFunc
	wake                           chan struct{}
	done                           chan struct{}
	mu                             sync.Mutex
	active                         map[string]execution
	wg                             sync.WaitGroup
	eventMu                        sync.Mutex
	eventChanged                   chan struct{}
}

func Start(store *storage.Store, worker runtime.Runtime, maxConcurrent, maxContextBytes int, limits ...Limits) (*Service, error) {
	if maxConcurrent < 1 {
		return nil, errors.New("max concurrency must be positive")
	}
	if err := store.Recover(context.Background()); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{Store: store, runtime: worker, maxConcurrent: maxConcurrent, maxContextBytes: maxContextBytes, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), done: make(chan struct{}), active: map[string]execution{}, eventChanged: make(chan struct{})}
	s.limits = Limits{PerAgent: 3, PerGroup: 4}
	if len(limits) > 0 {
		s.limits = limits[0]
	}
	if s.limits.PerAgent < 1 || s.limits.PerGroup < 1 {
		cancel()
		return nil, errors.New("concurrency limits must be positive")
	}
	go s.loop()
	s.Changed()
	return s, nil
}
func (s *Service) Close() { s.cancel(); <-s.done }
func (s *Service) signalEvents() {
	s.eventMu.Lock()
	close(s.eventChanged)
	s.eventChanged = make(chan struct{})
	s.eventMu.Unlock()
}
func (s *Service) Changed() {
	s.signalEvents()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *Service) EventSignal() <-chan struct{} {
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	return s.eventChanged
}
func (s *Service) Done() <-chan struct{} { return s.ctx.Done() }

func (s *Service) loop() {
	defer close(s.done)
	for {
		select {
		case <-s.ctx.Done():
			s.wg.Wait()
			if err := s.Store.Recover(context.Background()); err != nil {
				slog.Error("shutdown recovery failed", "error", err)
			}
			s.Changed()
			return
		case <-s.wake:
		}
		for s.ctx.Err() == nil {
			s.mu.Lock()
			if len(s.active) >= s.maxConcurrent {
				s.mu.Unlock()
				break
			}
			blocked := make([]string, 0, len(s.active))
			agents, groups := map[string]int{}, map[string]int{}
			for _, run := range s.active {
				blocked = append(blocked, run.sessionID)
				agents[run.agentID]++
				if run.groupID != "" {
					groups[run.groupID]++
				}
			}
			limits := storage.ClaimLimits{Sessions: blocked}
			for agent, count := range agents {
				if count >= s.limits.PerAgent {
					limits.Agents = append(limits.Agents, agent)
				}
			}
			for group, count := range groups {
				if count >= s.limits.PerGroup {
					limits.Groups = append(limits.Groups, group)
				}
			}
			r, err := s.Store.ClaimAvailable(s.ctx, limits)
			if err != nil {
				s.mu.Unlock()
				if !errors.Is(err, storage.ErrNotFound) && s.ctx.Err() == nil {
					slog.Error("queue claim failed", "error", err)
				}
				break
			}
			ctx, cancel := context.WithCancel(s.ctx)
			s.active[r.ID] = execution{cancel: cancel, sessionID: r.SessionID, agentID: r.AgentID, groupID: r.GroupID}
			s.wg.Add(1)
			s.mu.Unlock()
			s.signalEvents()
			go s.execute(ctx, r)
		}
	}
}
func (s *Service) execute(ctx context.Context, r storage.Run) {
	defer func() {
		s.mu.Lock()
		s.active[r.ID].cancel()
		delete(s.active, r.ID)
		s.mu.Unlock()
		s.wg.Done()
		s.Changed()
	}()
	code := "runtime_error"
	if err := ctx.Err(); err != nil {
		return
	}
	input, err := s.Store.Input(ctx, r)
	var assembly contextengine.Assembly
	if err == nil {
		budget := s.maxContextBytes
		if r.Runtime == "pi" {
			if policy, ok := s.runtime.(interface{ ContextBudget(string, int) int }); ok {
				budget = policy.ContextBudget(r.ModelID, budget)
			}
		}
		assembly, err = contextengine.Assemble(input, budget)
		if errors.Is(err, contextengine.ErrBudget) {
			code = "context_budget_exceeded"
		}
	}
	if err == nil {
		err = s.Store.PrepareContextWithMemories(ctx, r, assembly.Bytes, assembly.Omitted, assembly.OmittedMemories, assembly.Memories, assembly.Context.Messages...)
	}
	if err == nil {
		var output runtime.Result
		tools := []string{"memory_propose", "memory_read", "memory_revise", "memory_search", "read_message", "search_messages"}
		if r.GroupID != "" {
			tools = []string{"claim_task", "get_group_state", "list_tasks", "memory_propose", "memory_read", "memory_revise", "memory_search", "read_message", "search_messages", "send_message", "update_task", "write_resource"}
		}
		handleTool := func(toolCtx context.Context, call runtime.ToolCall) runtime.ToolResult {
			result := s.Store.ExecuteTool(toolCtx, r.ID, call)
			s.Changed()
			return result
		}
		output, err = s.runtime.Run(ctx, runtime.Request{Tools: tools, HandleTool: handleTool, RunID: r.ID, SessionID: r.SessionID, Runtime: r.Runtime, ModelID: r.ModelID, LastCommittedRunID: input.LastCommittedRunID, Context: assembly.Context}, func(chunk string) error {
			if len(chunk) > 64*1024 {
				return errors.New("runtime chunk exceeds limit")
			}
			if err := s.Store.Delta(ctx, r, chunk); err != nil {
				return err
			}
			s.signalEvents()
			return nil
		})
		if err == nil {
			err = s.Store.Finish(ctx, r, output, assembly.Bytes)
		}
		if err != nil {
			if usageErr := s.Store.RecordUsage(context.Background(), r, output, assembly.Bytes); usageErr != nil {
				slog.Error("usage persistence failed", "run_id", r.ID, "error", usageErr)
			}
		}
	}
	var runtimeFailure *runtime.Failure
	uncertain := false
	if errors.As(err, &runtimeFailure) {
		code = runtimeFailure.Code
		uncertain = runtimeFailure.Uncertain
	}
	if err != nil && s.ctx.Err() == nil && !errors.Is(err, storage.ErrInactive) {
		// A concurrent user cancellation wins in SQL; Fail cannot overwrite it.
		var failErr error
		if uncertain {
			failErr = s.Store.Interrupt(context.Background(), r, code)
		} else {
			failErr = s.Store.Fail(context.Background(), r, code)
		}
		if failErr != nil && !errors.Is(failErr, storage.ErrInactive) {
			slog.Error("run status persistence failed", "run_id", r.ID, "error", failErr)
		}
	}
}
func (s *Service) Cancel(ctx context.Context, owner, runID string) (storage.Run, error) {
	r, err := s.Store.Cancel(ctx, owner, runID)
	if err != nil {
		return r, err
	}
	s.mu.Lock()
	if active, ok := s.active[runID]; ok {
		active.cancel()
	}
	s.mu.Unlock()
	s.Changed()
	return r, nil
}
