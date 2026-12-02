import { createHash, createPublicKey, verify } from "node:crypto";
import { createReadStream } from "node:fs";
import { readFile } from "node:fs/promises";

// Read a saved Owner API response and the separate runner's exact combined log.
// Supply the trusted raw public key independently of both files.
try {
  const [receiptFile, logFile, pinnedKey] = process.argv.slice(2);
  if (process.argv.length !== 5)
    throw new Error(
      "Expected RECEIPT.json OUTPUT.log TRUSTED_PUBLIC_KEY_BASE64",
    );
  const r = JSON.parse(await readFile(receiptFile, "utf8"));
  const key = Buffer.from(pinnedKey, "base64");
  if (
    key.length !== 32 ||
    key.toString("base64") !== pinnedKey ||
    r.public_key !== pinnedKey
  )
    throw new Error("Unexpected signer");
  const ids = [r.execution_id, r.artifact_id, r.task_id, r.source_run_id];
  const uuid = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
  if (
    !ids.every(
      (id) => typeof id === "string" && id.length === 36 && uuid.test(id),
    ) ||
    !/^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(r.commit) ||
    r.command !== "go test -count=1 ./..." ||
    !Number.isInteger(r.exit_code) ||
    r.exit_code < 0 ||
    r.exit_code > 255
  )
    throw new Error("Unexpected signed fields");
  const hash = createHash("sha256");
  for await (const chunk of createReadStream(logFile)) hash.update(chunk);
  if (hash.digest("hex") !== r.output_sha256)
    throw new Error("Output digest mismatch");
  const payload = [
    "groupbot/test-receipt/v1",
    ...ids,
    r.commit,
    r.command,
    r.output_sha256,
    r.exit_code,
    "",
  ].join("\n");
  const publicKey = createPublicKey({
    key: { kty: "OKP", crv: "Ed25519", x: key.toString("base64url") },
    format: "jwk",
  });
  if (
    !verify(
      null,
      Buffer.from(payload),
      publicKey,
      Buffer.from(r.signature, "base64"),
    )
  )
    throw new Error("Invalid signature");
  console.log(
    JSON.stringify({
      verified: true,
      artifact_id: r.artifact_id,
      commit: r.commit,
      exit_code: r.exit_code,
    }),
  );
  process.exitCode = r.exit_code === 0 ? 0 : 1;
} catch (error) {
  console.error(error.message);
  process.exitCode = 2;
}
