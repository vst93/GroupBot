CREATE TABLE group_charters (
 group_id TEXT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
 owner_id TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 decision_rules_json TEXT NOT NULL DEFAULT '[]',
 quality_requirements_json TEXT NOT NULL DEFAULT '[]',
 budget_policy TEXT NOT NULL DEFAULT '',
 boundaries_json TEXT NOT NULL DEFAULT '[]',
 updated_by TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);

CREATE TABLE group_proposals (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 title TEXT NOT NULL,
 body TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','open','accepted','rejected','expired')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 decision TEXT NOT NULL DEFAULT '',
 decision_basis TEXT NOT NULL DEFAULT '',
 source_run_id TEXT NOT NULL DEFAULT '',
 author_agent_id TEXT NOT NULL DEFAULT '',
 expires_at TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX group_proposals_group_status ON group_proposals(group_id,status,updated_at,id);

CREATE TABLE proposal_opinions (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 proposal_id TEXT NOT NULL REFERENCES group_proposals(id) ON DELETE CASCADE,
 agent_id TEXT NOT NULL,
 position TEXT NOT NULL CHECK(position IN ('support','oppose','abstain')),
 comment TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 UNIQUE(proposal_id,agent_id)
);

CREATE TABLE group_capabilities (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 tag TEXT NOT NULL,
 description TEXT NOT NULL,
 constraints_text TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','revoked')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(group_id,tag)
);
CREATE INDEX group_capabilities_discovery ON group_capabilities(owner_id,status,tag,group_id);

CREATE TABLE cross_group_requests (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 requester_group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 provider_group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 capability_id TEXT NOT NULL REFERENCES group_capabilities(id),
 title TEXT NOT NULL,
 request_text TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'proposed' CHECK(status IN ('proposed','accepted','rejected','completed','cancelled')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 source_run_id TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX cross_group_requests_groups ON cross_group_requests(owner_id,requester_group_id,provider_group_id,status,updated_at);

CREATE TABLE cross_group_exchanges (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 request_id TEXT NOT NULL REFERENCES cross_group_requests(id) ON DELETE CASCADE,
 source_group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 target_group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 artifact_id TEXT NOT NULL REFERENCES artifacts(id),
 status TEXT NOT NULL DEFAULT 'offered' CHECK(status IN ('offered','accepted','rejected','revoked')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX cross_group_exchanges_target ON cross_group_exchanges(owner_id,target_group_id,status,updated_at);

CREATE TABLE group_strategy_policy (
 group_id TEXT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
 owner_id TEXT NOT NULL,
 proposal_id TEXT NOT NULL REFERENCES strategy_proposals(id),
 policy_text TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 updated_at TEXT NOT NULL
);

CREATE TABLE group_strategy_history (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 proposal_id TEXT NOT NULL REFERENCES strategy_proposals(id),
 operation TEXT NOT NULL CHECK(operation IN ('apply','rollback')),
 before_text TEXT NOT NULL DEFAULT '',
 after_text TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0),
 created_at TEXT NOT NULL
);
CREATE INDEX group_strategy_history_group ON group_strategy_history(group_id,revision,id);
