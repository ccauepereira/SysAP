import { repositoryRoot } from "./local-runtime.mjs";
import { runCommand } from "./run-command.mjs";

export function assertIntegrationRunner(environment = process.env) {
  if (environment.CI !== "true" || environment.GITHUB_ACTIONS !== "true") {
    throw new Error("integração com reset local só pode rodar no runner efêmero do GitHub Actions");
  }
}

export async function initializeIntegrationDatabase(databaseSession, executeCommand = runCommand) {
  await databaseSession.start({ requireInactive: true });
  await databaseSession.resetAndLint();
  await executeCommand("pnpm", ["db:env"], { cwd: repositoryRoot, env: process.env });
  return databaseSession.environment();
}

export function integrationAPIEnvironment(databaseEnvironment) {
  return { SYSAP_DATABASE_URL: databaseEnvironment.SYSAP_DATABASE_URL };
}
