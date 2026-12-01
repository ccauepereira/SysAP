import { spawn } from "node:child_process";
import { resolve } from "node:path";

// Render exposes the Next.js port only. Go stays on loopback for the BFF.
const port = Number(process.env.PORT || "10000");
if (!Number.isInteger(port) || port < 1024 || port > 65535 || port === 8080) {
  throw new Error("PORT must be an unprivileged port distinct from 8080");
}
const required = [
  "SYSAP_DATABASE_URL",
  "SYSAP_AUTH_JWT_ISSUER",
  "SYSAP_AUTH_JWT_AUDIENCE",
  "SYSAP_AUTH_JWKS_URL",
  "SYSAP_SUPABASE_AUTH_URL",
  "SYSAP_SUPABASE_SERVICE_ROLE_KEY",
  "SYSAP_OTP_PEPPER",
  "SYSAP_LOGIN_RATE_LIMIT_SECRET",
  "SYSAP_PASSWORD_RECOVERY_PEPPER",
  "SYSAP_GUARDIAN_ACTIVATION_PEPPER",
  "SYSAP_WEB_ORIGIN",
];
const missing = required.filter((key) => !process.env[key]);
if (missing.length) throw new Error(`Missing configuration: ${missing.join(", ")}`);
const origin = new URL(process.env.SYSAP_WEB_ORIGIN);
if (origin.protocol !== "https:" || origin.origin !== process.env.SYSAP_WEB_ORIGIN) {
  throw new Error("SYSAP_WEB_ORIGIN must be an HTTPS origin without a path");
}

const apiEnv = { ...process.env, SYSAP_ENV: "production", SYSAP_HTTP_ADDR: "127.0.0.1:8080" };
const webEnv = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith("SYSAP_")));
Object.assign(webEnv, {
  NODE_ENV: "production",
  SYSAP_WEB_ORIGIN: origin.origin,
  SYSAP_API_BASE_URL: "http://127.0.0.1:8080",
  SYSAP_COOKIE_SECURE: "true",
});
const processes = [
  spawn(resolve("sysap-api"), [], { stdio: "inherit", env: apiEnv }),
  spawn(process.execPath, ["node_modules/next/dist/bin/next", "start", "-H", "0.0.0.0", "-p", String(port)], {
    cwd: resolve("apps/web"), stdio: "inherit", env: webEnv,
  }),
];
let stopping = false;
let forcedExit;
function stop(code) {
  if (stopping) return;
  stopping = true;
  process.exitCode = code;
  for (const child of processes) if (child.exitCode === null && !child.killed) child.kill("SIGTERM");
  forcedExit = setTimeout(() => {
    for (const child of processes) if (child.exitCode === null && child.signalCode === null) child.kill("SIGKILL");
    process.exit(code);
  }, 12000);
  forcedExit.unref();
}
for (const child of processes) {
  child.on("error", (error) => { console.error("Service failed to start:", error.message); stop(1); });
  child.on("exit", (code, signal) => {
    if (!stopping) { console.error(`Service exited (${code ?? signal})`); stop(1); }
    if (processes.every((item) => item.exitCode !== null || item.signalCode !== null)) clearTimeout(forcedExit);
  });
}
process.on("SIGTERM", () => stop(0));
process.on("SIGINT", () => stop(0));
