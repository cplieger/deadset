// The bundler's configuration is built by a helper beside it.
import { withPresets } from "./scripts/presets.ts";
export default { ...withPresets({ entry: "./src/main.ts" }), plugins: { keyed: {} } };
