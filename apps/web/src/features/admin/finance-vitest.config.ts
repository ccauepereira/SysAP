import config from "../../../vitest.config";

// Focused finance tests must not load local environment files.
const financeConfig = { ...config, envDir: false as const };
export default financeConfig;
