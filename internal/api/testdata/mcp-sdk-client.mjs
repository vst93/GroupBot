import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(join(process.argv[2], "package.json"));
const { Client } = require("@modelcontextprotocol/sdk/client/index.js");
const {
  StreamableHTTPClientTransport,
} = require("@modelcontextprotocol/sdk/client/streamableHttp.js");
const { endpoint, token, ownerToken, groupID, revoked } = JSON.parse(
  readFileSync(0, "utf8"),
);
const url = new URL(endpoint);
assert.equal(url.protocol, "http:");
assert.equal(url.hostname, "127.0.0.1");

const options = { timeout: 5000 };
const transportFor = (credential) =>
  new StreamableHTTPClientTransport(url, {
    requestInit: { headers: { Authorization: `Bearer ${credential}` } },
  });
const newClient = () => new Client({ name: "groupbot-test", version: "1" });

async function expectUnauthorized(credential) {
  const client = newClient();
  try {
    await assert.rejects(client.connect(transportFor(credential), options), {
      code: 401,
    });
  } finally {
    await client.close();
  }
}

if (revoked) {
  await expectUnauthorized(token);
} else {
  await expectUnauthorized(ownerToken);
  const client = newClient();
  const transport = transportFor(token);
  try {
    await client.connect(transport, options);
    assert.equal(client.getServerVersion()?.name, "groupbot");
    assert.equal(transport.protocolVersion, "2024-11-05");
    const { tools } = await client.listTools({}, options);
    assert.equal(
      tools.filter(({ name }) => name === "groupbot_get_checkpoint").length,
      1,
    );
    const result = await client.callTool(
      { name: "groupbot_get_checkpoint", arguments: {} },
      undefined,
      options,
    );
    assert.equal(result.isError, false);
    assert.equal(result.content.length, 1);
    assert.equal(result.content[0].type, "text");
    const { checkpoint } = JSON.parse(result.content[0].text);
    assert.equal(checkpoint.group_id, groupID);
    assert.equal(checkpoint.objective, "MCP current checkpoint");
    assert.equal(checkpoint.status, "current");
  } finally {
    await client.close();
  }
}
