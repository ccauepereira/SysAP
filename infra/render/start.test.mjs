import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, mkdir, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const launcher = fileURLToPath(new URL("./start.mjs", import.meta.url));
const keys = ["SYSAP_DATABASE_URL", "SYSAP_AUTH_JWT_ISSUER", "SYSAP_AUTH_JWT_AUDIENCE", "SYSAP_AUTH_JWKS_URL", "SYSAP_SUPABASE_AUTH_URL", "SYSAP_SUPABASE_SERVICE_ROLE_KEY", "SYSAP_OTP_PEPPER", "SYSAP_LOGIN_RATE_LIMIT_SECRET", "SYSAP_PASSWORD_RECOVERY_PEPPER", "SYSAP_GUARDIAN_ACTIVATION_PEPPER"];
const env = Object.fromEntries(keys.map((key) => [key, "synthetic"]));

test("rejects missing production settings", async () => {
  const child = spawn(process.execPath, [launcher], { env: { PATH: process.env.PATH } });
  let err = "";
  child.stderr.on("data", (chunk) => { err += chunk; });
  const code = await new Promise((resolve) => child.on("close", resolve));
  assert.notEqual(code, 0);
  assert.match(err, /Missing configuration/);
});

test("terminates the web process if the API exits", async () => {
  const root = await mkdtemp(path.join(os.tmpdir(), "sysap-render-"));
  try {
    await mkdir(path.join(root, "apps/web/node_modules/next/dist/bin"), { recursive: true });
    await writeFile(path.join(root, "sysap-api"), "#!/bin/sh\nsleep 1\nexit 7\n", { mode: 0o755 });
    await writeFile(path.join(root, "apps/web/node_modules/next/dist/bin/next"), "setInterval(() => {}, 1000);\n");
    const child = spawn(process.execPath, [launcher], { cwd: root, env: { ...process.env, ...env, SYSAP_WEB_ORIGIN: "https://example.test" }, stdio: "ignore" });
    const code = await new Promise((resolve) => child.on("close", resolve));
    assert.equal(code, 1);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
