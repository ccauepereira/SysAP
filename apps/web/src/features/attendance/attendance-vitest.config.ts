import config from "../../../vitest.config";

// Do not load environment files for these isolated tests.
const attendanceConfig = { ...config, envDir: false as const };
export default attendanceConfig;
