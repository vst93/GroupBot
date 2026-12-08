package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// NativeProfile references an existing native installation and configuration.
// It contains no model, credential, system prompt or copy of the user's files.
// An empty AgentDir inherits Pi's default; a nonempty one is an explicit reference.
type NativeProfile struct {
	ID            string `json:"id"`
	Generation    int    `json:"generation"`
	Name          string `json:"name"`
	BinaryPath    string `json:"binary_path"`
	CWD           string `json:"cwd"`
	AgentDir      string `json:"agent_dir"`
	TrustMode     string `json:"trust_mode"`
	MaxRunSeconds int    `json:"max_run_seconds"`
	// InheritExtensions loads the Profile's own Pi extensions, packages and MCP
	// servers. It is off by default: a spawning extension cannot start under the
	// macOS single-process supervisor, and the product extension already denies
	// every non-GroupBot tool.
	InheritExtensions bool `json:"inherit_extensions"`
	// DenyChildProcesses applies the macOS single-process policy. It is opt-out
	// because it also blocks a launcher shim, which resolves its own path by
	// forking and therefore fails before the RPC handshake.
	DenyChildProcesses bool `json:"deny_child_processes"`
	// SkillsDirs are absolute skill paths handed to Pi as repeated --skill
	// arguments. They are explicit references, never copied into GroupBot.
	SkillsDirs []string `json:"skills_dirs"`
	CreatedAt  string   `json:"created_at"`
}

type NativeBinding struct {
	AgentID string `json:"agent_id"`
	// Generation is the Agent's execution-profile assignment generation. Changing
	// profiles never reuses the old model context, even if both profiles are v1.
	Generation        int    `json:"generation"`
	ProfileID         string `json:"profile_id"`
	ProfileGeneration int    `json:"profile_generation"`
}

type NativeSession struct {
	SessionID         string `json:"session_id"`
	ConversationID    string `json:"conversation_id"`
	AgentID           string `json:"agent_id"`
	Generation        int    `json:"generation"`
	ProfileID         string `json:"profile_id"`
	ProfileGeneration int    `json:"profile_generation"`
	Reference         string `json:"reference"`
	NativeID          string `json:"native_id"`
	State             string `json:"state"`
	ErrorCode         string `json:"error_code"`
}

const nativeProfileColumns = "id,generation,name,binary_path,cwd,agent_dir,trust_mode,max_run_seconds,inherit_extensions,deny_child_processes,skills_dirs,created_at"

func scanNativeProfile(row interface{ Scan(...any) error }) (NativeProfile, error) {
	var p NativeProfile
	var skills string
	err := row.Scan(&p.ID, &p.Generation, &p.Name, &p.BinaryPath, &p.CWD, &p.AgentDir, &p.TrustMode, &p.MaxRunSeconds, &p.InheritExtensions, &p.DenyChildProcesses, &skills, &p.CreatedAt)
	if err == nil {
		if json.Unmarshal([]byte(skills), &p.SkillsDirs) != nil {
			p.SkillsDirs = nil
		}
	}
	return p, mapped(err)
}

// ValidReference reports whether the stored configuration fields are valid.
func (p NativeProfile) ValidReference() bool {
	validPath := func(path string) bool {
		return filepath.IsAbs(path) && filepath.Clean(path) == path && len(path) <= 4096 && !strings.ContainsAny(path, "\x00\r\n") && utf8.ValidString(path)
	}
	if len(p.SkillsDirs) > 16 {
		return false
	}
	for _, skill := range p.SkillsDirs {
		if !validPath(skill) {
			return false
		}
	}
	return strings.TrimSpace(p.Name) != "" && utf8.ValidString(p.Name) && utf8.RuneCountInString(p.Name) <= 80 && validPath(p.BinaryPath) && validPath(p.CWD) && (p.AgentDir == "" || validPath(p.AgentDir)) && p.TrustMode == "personal_trusted_local" && p.MaxRunSeconds >= 5 && p.MaxRunSeconds <= 3600
}

// SaveNativeProfile appends an immutable reference version. It does not probe the
// CLI, copy configurations, authorize autonomy or change existing Agent bindings.
// profileID="", expectedGeneration=0 creates a profile; other calls are CAS revisions.
func (s *Store) SaveNativeProfile(ctx context.Context, owner, profileID string, expectedGeneration int, p NativeProfile) (NativeProfile, error) {
	if !s.nativeDevelopment || owner == "" || !p.ValidReference() {
		return NativeProfile{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NativeProfile{}, err
	}
	defer tx.Rollback()
	if profileID == "" {
		if expectedGeneration != 0 {
			return NativeProfile{}, ErrConflict
		}
		profileID = id()
	} else {
		var generation int
		if err = tx.QueryRowContext(ctx, "SELECT MAX(generation) FROM native_profiles WHERE id=? AND owner_id=? HAVING count(*)>0", profileID, owner).Scan(&generation); err != nil {
			return NativeProfile{}, mapped(err)
		}
		if generation != expectedGeneration {
			return NativeProfile{}, ErrConflict
		}
	}
	p.ID, p.Generation, p.CreatedAt = profileID, expectedGeneration+1, now()
	encodedSkills, err := json.Marshal(p.SkillsDirs)
	if err != nil {
		return NativeProfile{}, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO native_profiles(id,generation,owner_id,name,binary_path,cwd,agent_dir,trust_mode,max_run_seconds,inherit_extensions,deny_child_processes,skills_dirs,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", p.ID, p.Generation, owner, p.Name, p.BinaryPath, p.CWD, p.AgentDir, p.TrustMode, p.MaxRunSeconds, p.InheritExtensions, p.DenyChildProcesses, string(encodedSkills), p.CreatedAt)
	if err != nil {
		return NativeProfile{}, err
	}
	return p, tx.Commit()
}

// ArchiveNativeProfile removes a Profile reference from active selection while
// retaining every immutable generation. A bound Profile remains visible until
// its Agent is explicitly rebound or archived.
func (s *Store) ArchiveNativeProfile(ctx context.Context, owner, profileID string) error {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return err
	}
	if !s.nativeDevelopment {
		return ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM native_profiles WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='profile' AND a.resource_id=native_profiles.id)", profileID, owner).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM native_agent_profiles b JOIN agents a ON a.id=b.agent_id WHERE b.profile_id=? AND a.owner_id=? AND a.archived=0", profileID, owner).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO resource_archives(resource_type,resource_id,owner_id,archived_at) VALUES('profile',?,?,?)", profileID, owner, now()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) NativeProfile(ctx context.Context, owner, profileID string, generation int) (NativeProfile, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return NativeProfile{}, err
	}
	if !s.nativeDevelopment {
		return NativeProfile{}, ErrNotFound
	}
	return scanNativeProfile(s.db.QueryRowContext(ctx, "SELECT "+nativeProfileColumns+" FROM native_profiles WHERE id=? AND generation=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='profile' AND a.resource_id=native_profiles.id)", profileID, generation, owner))
}

func (s *Store) NativeProfiles(ctx context.Context, owner string) ([]NativeProfile, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return nil, err
	}
	out := []NativeProfile{}
	if !s.nativeDevelopment {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+nativeProfileColumns+" FROM native_profiles p WHERE owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='profile' AND a.resource_id=p.id) AND generation=(SELECT MAX(generation) FROM native_profiles WHERE id=p.id) ORDER BY created_at,id LIMIT 500", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanNativeProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CreateNativeAgent(ctx context.Context, owner, name, instructions, profileID string, profileGeneration int) (Agent, error) {
	return s.CreateNativeAgentWithDetails(ctx, owner, name, instructions, "", "", profileID, profileGeneration)
}

func (s *Store) CreateNativeAgentWithDetails(ctx context.Context, owner, name, instructions, personality, modelID, profileID string, profileGeneration int) (Agent, error) {
	if !s.nativeDevelopment || strings.TrimSpace(name) == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 80 || !utf8.ValidString(instructions) || len(instructions) > 8000 {
		return Agent{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Agent{}, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM native_profiles WHERE id=? AND generation=? AND owner_id=?", profileID, profileGeneration, owner).Scan(&exists); err != nil {
		return Agent{}, mapped(err)
	}
	if !utf8.ValidString(personality) || len(personality) > 8000 || !utf8.ValidString(modelID) || len(modelID) > 300 || strings.ContainsAny(modelID, "\r\n") {
		return Agent{}, ErrConflict
	}
	a := Agent{ID: id(), Name: name, Instructions: instructions, Personality: personality, ModelID: modelID, Runtime: "pi-native", CreatedAt: now()}
	if err = ensureAgentDetailsTx(ctx, tx); err != nil {
		return Agent{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO agents(id,owner_id,name,instructions,runtime,created_at,model_id) VALUES(?,?,?,?,?,?,?)", a.ID, owner, name, instructions, a.Runtime, a.CreatedAt, ""); err != nil {
		return Agent{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO agent_details(agent_id,personality,model_id) VALUES(?,?,?) ON CONFLICT(agent_id) DO UPDATE SET personality=excluded.personality,model_id=excluded.model_id", a.ID, personality, modelID); err != nil {
		return Agent{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO native_agent_profiles(agent_id,generation,profile_id,profile_generation) VALUES(?,1,?,?)", a.ID, profileID, profileGeneration); err != nil {
		return Agent{}, err
	}
	return a, tx.Commit()
}

func (s *Store) NativeBinding(ctx context.Context, owner, agent string) (NativeBinding, error) {
	if !s.nativeDevelopment {
		return NativeBinding{}, ErrNotFound
	}
	var b NativeBinding
	err := s.db.QueryRowContext(ctx, "SELECT b.agent_id,b.generation,b.profile_id,b.profile_generation FROM native_agent_profiles b JOIN agents a ON a.id=b.agent_id WHERE a.id=? AND a.owner_id=? AND a.archived=0", agent, owner).Scan(&b.AgentID, &b.Generation, &b.ProfileID, &b.ProfileGeneration)
	return b, mapped(err)
}

// RebindNativeAgent is an explicit, optimistic user operation, never automatic
// runtime switching. Unsettled work blocks it; old native files remain untouched.
func (s *Store) RebindNativeAgent(ctx context.Context, owner, agent, profileID string, profileGeneration, expectedGeneration int) (NativeBinding, error) {
	if !s.nativeDevelopment {
		return NativeBinding{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NativeBinding{}, err
	}
	defer tx.Rollback()
	var b NativeBinding
	err = tx.QueryRowContext(ctx, "SELECT b.agent_id,b.generation,b.profile_id,b.profile_generation FROM native_agent_profiles b JOIN agents a ON a.id=b.agent_id WHERE a.id=? AND a.owner_id=? AND a.archived=0", agent, owner).Scan(&b.AgentID, &b.Generation, &b.ProfileID, &b.ProfileGeneration)
	if err != nil {
		return b, mapped(err)
	}
	if b.Generation != expectedGeneration || (b.ProfileID == profileID && b.ProfileGeneration == profileGeneration) {
		return b, ErrConflict
	}
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM native_profiles WHERE id=? AND generation=? AND owner_id=?", profileID, profileGeneration, owner).Scan(&exists); err != nil {
		return b, mapped(err)
	}
	var busy int
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM runs WHERE agent_id=? AND status IN ('queued','running','interrupted')) + (SELECT count(*) FROM native_sessions n JOIN sessions s ON s.id=n.session_id WHERE s.agent_id=? AND n.state IN ('busy','quarantined'))`, agent, agent).Scan(&busy); err != nil {
		return b, err
	}
	if busy != 0 {
		return b, ErrConflict
	}
	b.Generation++
	b.ProfileID = profileID
	b.ProfileGeneration = profileGeneration
	if _, err = tx.ExecContext(ctx, "UPDATE native_agent_profiles SET generation=?,profile_id=?,profile_generation=? WHERE agent_id=?", b.Generation, profileID, profileGeneration, agent); err != nil {
		return b, err
	}
	// Preserve old references for inspection; no content is read or copied.
	if _, err = tx.ExecContext(ctx, "UPDATE native_sessions SET state='retired' WHERE session_id IN (SELECT id FROM sessions WHERE agent_id=?)", agent); err != nil {
		return b, err
	}
	if err = eventNativeBinding(ctx, tx, b); err != nil {
		return b, err
	}
	return b, tx.Commit()
}

func eventNativeBinding(ctx context.Context, tx *sql.Tx, b NativeBinding) error {
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT c.id FROM conversations c LEFT JOIN sessions s ON s.conversation_id=c.id WHERE c.agent_id=? OR s.agent_id=?", b.AgentID, b.AgentID)
	if err != nil {
		return err
	}
	var conversations []string
	for rows.Next() {
		var c string
		if err = rows.Scan(&c); err != nil {
			rows.Close()
			return err
		}
		conversations = append(conversations, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, c := range conversations {
		if err = event(ctx, tx, c, "native.profile_changed", b); err != nil {
			return err
		}
	}
	return nil
}

func ensureNativeSession(ctx context.Context, tx *sql.Tx, conversation, agent string) (string, error) {
	return ensureNativeReference(ctx, tx, conversation, agent, true)
}
func ensureNativeReference(ctx context.Context, tx *sql.Tx, conversation, agent string, usable bool) (string, error) {
	var generation, profileGeneration int
	var profileID string
	var group string
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(group_id,'') FROM conversations WHERE id=?", conversation).Scan(&group); err != nil {
		return "", mapped(err)
	}
	scope := "c.agent_id=a.id AND c.group_id IS NULL"
	if group != "" {
		scope = "EXISTS(SELECT 1 FROM memberships m WHERE m.group_id=c.group_id AND m.agent_id=a.id)"
	}
	query := `SELECT b.generation,b.profile_id,b.profile_generation FROM native_agent_profiles b JOIN agents a ON a.id=b.agent_id JOIN conversations c ON c.id=? WHERE a.id=? AND a.archived=0 AND c.owner_id=a.owner_id AND ` + scope
	if group != "" {
		query = strings.Replace(query, "FROM memberships m WHERE", "FROM memberships m JOIN native_groups g ON g.group_id=m.group_id WHERE", 1)
	}
	err := tx.QueryRowContext(ctx, query, conversation, agent).Scan(&generation, &profileID, &profileGeneration)
	if err != nil {
		return "", mapped(err)
	}
	var session, state string
	err = tx.QueryRowContext(ctx, "SELECT s.id,n.state FROM sessions s JOIN native_sessions n ON n.session_id=s.id WHERE s.conversation_id=? AND s.agent_id=? AND s.generation=?", conversation, agent, generation).Scan(&session, &state)
	if err == nil {
		if state == "retired" || (usable && state != "new" && state != "ready" && state != "busy") {
			return "", ErrConflict
		}
		return session, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	session = id()
	if _, err = tx.ExecContext(ctx, "INSERT INTO sessions(id,conversation_id,agent_id,generation) VALUES(?,?,?,?)", session, conversation, agent, generation); err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO native_sessions(session_id,profile_id,profile_generation,reference,state) VALUES(?,?,?,?,'new')", session, profileID, profileGeneration, session+".jsonl")
	return session, err
}

func (s *Store) NativeSessions(ctx context.Context, owner, conversation string) ([]NativeSession, error) {
	if _, err := s.Conversation(ctx, owner, conversation); err != nil {
		return nil, err
	}
	out := []NativeSession{}
	if !s.nativeDevelopment {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.id,s.conversation_id,s.agent_id,s.generation,n.profile_id,n.profile_generation,n.reference,n.native_id,n.state,n.error_code FROM sessions s JOIN native_sessions n ON n.session_id=s.id WHERE s.conversation_id=? ORDER BY s.generation`, conversation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n NativeSession
		if err = rows.Scan(&n.SessionID, &n.ConversationID, &n.AgentID, &n.Generation, &n.ProfileID, &n.ProfileGeneration, &n.Reference, &n.NativeID, &n.State, &n.ErrorCode); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
