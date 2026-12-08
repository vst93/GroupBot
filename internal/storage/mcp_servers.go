package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// MCPServer is an Owner-registered remote MCP server. It stores references only:
// a URL or executable plus non-secret headers. Credentials stay in the Pi-side
// environment or OAuth store, so a database backup never contains a token.
type MCPServer struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Transport   string            `json:"transport"`
	Target      string            `json:"target"`
	Args        []string          `json:"args"`
	Headers     map[string]string `json:"headers"`
	Description string            `json:"description"`
	Enabled     bool              `json:"enabled"`
	Revision    int64             `json:"revision"`
	CreatedAt   string            `json:"created_at"`
	UpdatedAt   string            `json:"updated_at"`
}

// mcpNamePattern matches Pi's own rule: letters, digits, underscore and dash.
// Anything else would be silently mangled into a tool name.
var mcpNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// headerNamePattern keeps obviously non-header keys out; header values are not
// pattern-checked because ${ENV} references are legitimate.
var headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// mcpServerSchema is created lazily for both migration lines: the legacy line is
// pinned at 013 and would never run a new migration file.
const mcpServerSchema = `CREATE TABLE IF NOT EXISTS mcp_servers (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL CHECK(length(name) BETWEEN 1 AND 64),
 transport TEXT NOT NULL CHECK(transport IN ('http','stdio')),
 target TEXT NOT NULL CHECK(length(target) BETWEEN 1 AND 4096),
 args TEXT NOT NULL DEFAULT '[]',
 headers TEXT NOT NULL DEFAULT '{}',
 description TEXT NOT NULL DEFAULT '' CHECK(length(description) <= 500),
 enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(owner_id,name)
)`

func (s *Store) ensureMCPServers(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, mcpServerSchema)
	return err
}

func ensureMCPServersTx(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, mcpServerSchema)
	return err
}

const mcpServerColumns = "id,name,transport,target,args,headers,description,enabled,revision,created_at,updated_at"

func scanMCPServer(row interface{ Scan(...any) error }) (MCPServer, error) {
	var item MCPServer
	var args, headers string
	err := row.Scan(&item.ID, &item.Name, &item.Transport, &item.Target, &args, &headers, &item.Description, &item.Enabled, &item.Revision, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return MCPServer{}, mapped(err)
	}
	if json.Unmarshal([]byte(args), &item.Args) != nil {
		item.Args = []string{}
	}
	if json.Unmarshal([]byte(headers), &item.Headers) != nil {
		item.Headers = map[string]string{}
	}
	return item, nil
}

// validateMCPServer normalizes and bounds a registration. It returns the
// normalized value so the caller never stores what the client sent verbatim.
func validateMCPServer(item MCPServer) (MCPServer, error) {
	item.Name = strings.TrimSpace(item.Name)
	item.Target = strings.TrimSpace(item.Target)
	item.Description = strings.TrimSpace(item.Description)
	if !mcpNamePattern.MatchString(item.Name) {
		return MCPServer{}, ErrConflict
	}
	if !utf8.ValidString(item.Description) || utf8.RuneCountInString(item.Description) > 500 {
		return MCPServer{}, ErrConflict
	}
	switch item.Transport {
	case "http":
		parsed, err := url.Parse(item.Target)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
			return MCPServer{}, ErrConflict
		}
		// A URL with embedded credentials would put a secret in the database.
		if parsed.RawQuery != "" && strings.Contains(strings.ToLower(parsed.RawQuery), "token") {
			return MCPServer{}, ErrConflict
		}
		item.Args = []string{}
	case "stdio":
		if !filepath.IsAbs(item.Target) || len(item.Target) > 4096 || strings.ContainsAny(item.Target, "\x00\r\n") {
			return MCPServer{}, ErrConflict
		}
		// stdio needs headers to be empty: they belong to HTTP.
		item.Headers = map[string]string{}
	default:
		return MCPServer{}, ErrConflict
	}
	if len(item.Args) > 32 {
		return MCPServer{}, ErrConflict
	}
	for _, arg := range item.Args {
		if len(arg) > 500 || !utf8.ValidString(arg) || strings.ContainsAny(arg, "\x00\r\n") {
			return MCPServer{}, ErrConflict
		}
	}
	if len(item.Headers) > 16 {
		return MCPServer{}, ErrConflict
	}
	for key, value := range item.Headers {
		if !headerNamePattern.MatchString(key) || len(value) > 1000 || !utf8.ValidString(value) || strings.ContainsAny(value, "\x00\r\n") {
			return MCPServer{}, ErrConflict
		}
		// A literal secret must not be stored; only an ${ENV} reference is
		// allowed for auth-shaped headers.
		lower := strings.ToLower(key)
		if (lower == "authorization" || lower == "x-api-key" || strings.Contains(lower, "token")) && !strings.Contains(value, "${") {
			return MCPServer{}, ErrConflict
		}
	}
	return item, nil
}

func (s *Store) CreateMCPServer(ctx context.Context, owner string, item MCPServer) (MCPServer, error) {
	if err := s.ensureMCPServers(ctx); err != nil {
		return MCPServer{}, err
	}
	item, err := validateMCPServer(item)
	if err != nil {
		return MCPServer{}, err
	}
	args, err := json.Marshal(item.Args)
	if err != nil {
		return MCPServer{}, err
	}
	headers, err := json.Marshal(item.Headers)
	if err != nil {
		return MCPServer{}, err
	}
	stamp := now()
	item.ID, item.Revision, item.CreatedAt, item.UpdatedAt = id(), 1, stamp, stamp
	_, err = s.db.ExecContext(ctx, "INSERT INTO mcp_servers(id,owner_id,name,transport,target,args,headers,description,enabled,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", item.ID, owner, item.Name, item.Transport, item.Target, string(args), string(headers), item.Description, item.Enabled, item.Revision, item.CreatedAt, item.UpdatedAt)
	if err != nil {
		return MCPServer{}, mappedConstraint(err)
	}
	return item, nil
}

// UpdateMCPServer uses an explicit revision so two tabs cannot silently
// overwrite each other's enable/disable decision.
func (s *Store) UpdateMCPServer(ctx context.Context, owner, id string, expectedRevision int64, patch MCPServer) (MCPServer, error) {
	if err := s.ensureMCPServers(ctx); err != nil {
		return MCPServer{}, err
	}
	if expectedRevision < 1 {
		return MCPServer{}, ErrConflict
	}
	current, err := s.MCPServer(ctx, owner, id)
	if err != nil {
		return MCPServer{}, err
	}
	if current.Revision != expectedRevision {
		return MCPServer{}, ErrConflict
	}
	// Name, transport and target are immutable. Re-pointing an approved server
	// at a different endpoint would silently widen what the model can reach, so
	// a different target means a new registration instead of an edit.
	patch.ID, patch.Name, patch.Transport, patch.Target = current.ID, current.Name, current.Transport, current.Target
	if patch.Args == nil {
		patch.Args = current.Args
	}
	if patch.Headers == nil {
		patch.Headers = current.Headers
	}
	if patch.Description == "" {
		patch.Description = current.Description
	}
	patch, err = validateMCPServer(patch)
	if err != nil {
		return MCPServer{}, err
	}
	args, err := json.Marshal(patch.Args)
	if err != nil {
		return MCPServer{}, err
	}
	headers, err := json.Marshal(patch.Headers)
	if err != nil {
		return MCPServer{}, err
	}
	result, err := s.db.ExecContext(ctx, "UPDATE mcp_servers SET target=?,args=?,headers=?,description=?,enabled=?,revision=revision+1,updated_at=? WHERE id=? AND owner_id=? AND revision=?", patch.Target, string(args), string(headers), patch.Description, patch.Enabled, now(), id, owner, expectedRevision)
	if err != nil {
		return MCPServer{}, err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return MCPServer{}, ErrConflict
	}
	return s.MCPServer(ctx, owner, id)
}

func (s *Store) DeleteMCPServer(ctx context.Context, owner, id string, expectedRevision int64) error {
	if err := s.ensureMCPServers(ctx); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, "DELETE FROM mcp_servers WHERE id=? AND owner_id=? AND revision=?", id, owner, expectedRevision)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MCPServer(ctx context.Context, owner, id string) (MCPServer, error) {
	if err := s.ensureMCPServers(ctx); err != nil {
		return MCPServer{}, err
	}
	return scanMCPServer(s.db.QueryRowContext(ctx, "SELECT "+mcpServerColumns+" FROM mcp_servers WHERE id=? AND owner_id=?", id, owner))
}

func (s *Store) MCPServers(ctx context.Context, owner string) ([]MCPServer, error) {
	if err := s.ensureMCPServers(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+mcpServerColumns+" FROM mcp_servers WHERE owner_id=? ORDER BY name", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []MCPServer{}
	for rows.Next() {
		item, err := scanMCPServer(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// EnabledMCPServers returns what the Extension should register, sorted by name
// so the Pi-side registration order is deterministic.
func (s *Store) EnabledMCPServers(ctx context.Context, owner string) ([]MCPServer, error) {
	if err := s.ensureMCPServers(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+mcpServerColumns+" FROM mcp_servers WHERE owner_id=? AND enabled=1 ORDER BY name", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []MCPServer{}
	for rows.Next() {
		item, err := scanMCPServer(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

// MCPServersForAgent resolves the servers a Run should expose. It is a separate
// function from EnabledMCPServers so per-Agent scoping can be added without
// changing every caller; today every enabled server is shared by the Owner's
// Agents, which matches how Profiles already share an Owner.
func (s *Store) MCPServersForAgent(ctx context.Context, owner, agentID string) ([]MCPServer, error) {
	if err := s.ensureMCPServers(ctx); err != nil {
		return nil, err
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM agents WHERE id=? AND owner_id=? AND archived=0", agentID, owner).Scan(&exists); err != nil {
		return nil, err
	}
	if exists != 1 {
		return nil, ErrNotFound
	}
	return s.EnabledMCPServers(ctx, owner)
}

// mcpServersEnvTx is the transaction-bound variant. NativeInput runs inside a
// transaction and the store keeps one connection, so a nested s.db call would
// block until the transaction times out.
func (s *Store) mcpServersEnvTx(ctx context.Context, tx *sql.Tx, owner, agentID string) (string, error) {
	if err := ensureMCPServersTx(ctx, tx); err != nil {
		return "", err
	}
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM agents WHERE id=? AND owner_id=? AND archived=0", agentID, owner).Scan(&exists); err != nil {
		return "", err
	}
	if exists != 1 {
		return "", ErrNotFound
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+mcpServerColumns+" FROM mcp_servers WHERE owner_id=? AND enabled=1 ORDER BY name", owner)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []MCPServer{}
	for rows.Next() {
		item, scanErr := scanMCPServer(rows)
		if scanErr != nil {
			return "", scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	return encodeMCPServers(items)
}

// MCPServerEnv is the JSON the Extension reads. It is a plain array rather than
// a map so ordering is preserved and a duplicate name cannot silently win.
func (s *Store) MCPServerEnv(ctx context.Context, owner, agentID string) (string, error) {
	items, err := s.MCPServersForAgent(ctx, owner, agentID)
	if err != nil {
		return "", err
	}
	return encodeMCPServers(items)
}

func encodeMCPServers(items []MCPServer) (string, error) {
	type wire struct {
		Name        string            `json:"name"`
		Transport   string            `json:"transport"`
		Target      string            `json:"target"`
		Args        []string          `json:"args,omitempty"`
		Headers     map[string]string `json:"headers,omitempty"`
		Description string            `json:"description,omitempty"`
	}
	out := make([]wire, 0, len(items))
	for _, item := range items {
		out = append(out, wire{Name: item.Name, Transport: item.Transport, Target: item.Target, Args: item.Args, Headers: item.Headers, Description: item.Description})
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
