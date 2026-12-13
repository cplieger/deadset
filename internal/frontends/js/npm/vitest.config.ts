import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    include: ["src/**/*.test.ts", "scripts/**/*.test.ts"],
    globalSetup: ["./__test-helpers__/host-setup.ts"],
    setupFiles: ["./__test-helpers__/fc-strict-setup.ts"],
    expect: { requireAssertions: true },
    // A case analyzing a tree starts the host and its worker, about a second alone and
    // several times that with every file's workers sharing four CPUs.
    testTimeout: 30_000,
  },
});
