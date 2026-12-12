import { defineConfig } from '@playwright/test';

// Live generation is opt-in: it sends only the checked-in public fixtures but
// consumes real model quota. It must never run as part of the normal CI suite.
if (process.env.COURSE_GENERATOR_LIVE_ACCEPTANCE !== '1') {
  throw new Error('Set COURSE_GENERATOR_LIVE_ACCEPTANCE=1 and start the isolated acceptance-server first.');
}
export default defineConfig({
  testDir: './frontend/e2e-live', outputDir: './test-results/live',
  fullyParallel: false, workers: 1, retries: 0, timeout: 900_000,
  expect: { timeout: 180_000 }, reporter: [['list']],
  use: { baseURL: 'http://127.0.0.1:17378', actionTimeout: 30_000, navigationTimeout: 30_000, reducedMotion: 'reduce', trace: 'off', screenshot: 'only-on-failure' },
});
