import config from "../../../vitest.config";

// Focused tests do not load local environment files.
const evaluationConfig = { ...config, envDir: false as const };
export default evaluationConfig;
