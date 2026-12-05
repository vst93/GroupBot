package service

import (
	"context"
	"groupbot/internal/storage"
)

// Membership changes use the same lock as scheduling. A cancelled but still
// draining worker retains its scope until actual process exit.
func (s *Service) SetMember(ctx context.Context, owner, group, agent string, present bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.Store.Group(ctx, owner, group); err != nil {
		return err
	}
	if !present {
		for _, active := range s.active {
			if active.groupID == group && active.agentID == agent {
				return storage.ErrConflict
			}
		}
	}
	if err := s.Store.SetMember(ctx, owner, group, agent, present); err != nil {
		return err
	}
	s.Changed()
	return nil
}
func (s *Service) ResolveTask(ctx context.Context, owner, taskID, action string) (storage.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, err := s.Store.Task(ctx, owner, taskID)
	if err != nil {
		return task, err
	}
	for _, active := range s.active {
		if active.groupID == task.GroupID && active.agentID == task.ClaimedBy {
			return task, storage.ErrConflict
		}
	}
	return s.Store.ResolveTask(ctx, owner, taskID, action)
}

func (s *Service) ArchiveAgent(ctx context.Context, owner, agent string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.Store.Agent(ctx, owner, agent); err != nil {
		return err
	}
	for _, active := range s.active {
		if active.agentID == agent {
			return storage.ErrConflict
		}
	}
	if err := s.Store.ArchiveAgent(ctx, owner, agent); err != nil {
		return err
	}
	s.Changed()
	return nil
}

func (s *Service) ArchiveNativeProfile(ctx context.Context, owner, profile string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, active := range s.active {
		binding, err := s.Store.NativeBinding(ctx, owner, active.agentID)
		if err == nil && binding.ProfileID == profile {
			return storage.ErrConflict
		}
	}
	if err := s.Store.ArchiveNativeProfile(ctx, owner, profile); err != nil {
		return err
	}
	s.Changed()
	return nil
}

func (s *Service) ArchiveConversation(ctx context.Context, owner, conversation string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, active := range s.active {
		if active.sessionID != "" {
			current, err := s.Store.Conversation(ctx, owner, conversation)
			if err != nil {
				return err
			}
			for _, session := range current.SessionIDs {
				if session == active.sessionID {
					return storage.ErrConflict
				}
			}
		}
	}
	if err := s.Store.ArchiveConversation(ctx, owner, conversation); err != nil {
		return err
	}
	s.Changed()
	return nil
}

func (s *Service) ArchiveGroup(ctx context.Context, owner, group string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, active := range s.active {
		if active.groupID == group {
			return storage.ErrConflict
		}
	}
	if err := s.Store.ArchiveGroup(ctx, owner, group); err != nil {
		return err
	}
	s.Changed()
	return nil
}

// Serialize an explicit Profile change with queue claims. A cancelled but still
// draining execution and durable unknown ownership both block context changes.
func (s *Service) RebindNativeAgent(ctx context.Context, owner, agent, profile string, profileGeneration, expectedGeneration int) (storage.NativeBinding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, active := range s.active {
		if active.agentID == agent {
			return storage.NativeBinding{}, storage.ErrConflict
		}
	}
	binding, err := s.Store.RebindNativeAgent(ctx, owner, agent, profile, profileGeneration, expectedGeneration)
	if err == nil {
		s.Changed()
	}
	return binding, err
}
