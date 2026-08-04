import { defineConfig } from "vitest/config";
import { fileURLToPath } from "node:url";

/**
 * The test runner resolves `@/` the way everything else does.
 *
 * There was no config at all, so vitest ran on its defaults and knew nothing
 * about the alias in tsconfig.json. That worked only for as long as every test
 * imported by relative path — the moment one reached for a component, which
 * imports `@/lib/api` like the whole rest of the codebase does, the suite failed
 * to load with "Cannot find package '@/lib/api'".
 *
 * The alias is not a test convenience; it is how this app is written. A runner
 * that cannot follow it can only ever test the parts of the code that avoid it.
 */
export default defineConfig({
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
});
