import { defineConfig } from '@playwright/test';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const data = mkdtempSync(join(tmpdir(), 'course-ui-mobile-'));
export default defineConfig({
  testDir: './frontend/e2e-http', testMatch: 'mobile.spec.ts',
  outputDir: './.cache/mobile-acceptance', fullyParallel: false, workers: 1, timeout: 90_000,
  use: { baseURL: 'http://127.0.0.1:17379', isMobile: true, hasTouch: true, viewport: { width: 390, height: 844 }, deviceScaleFactor: 1, reducedMotion: 'reduce', trace: 'retain-on-failure', screenshot: 'only-on-failure' },
  projects: [{ name: 'chromium-touch', use: { browserName: 'chromium' } }, { name: 'webkit-touch', use: { browserName: 'webkit' } }],
  reporter: [['list']],
  webServer: { command: 'go run ./cmd/server serve --addr 127.0.0.1:17379', url: 'http://127.0.0.1:17379/api/session', reuseExistingServer: false, timeout: 120_000, env: { COURSE_GENERATOR_DATA_DIR: join(data, 'app'), COURSE_GENERATOR_LEGACY_DIR: join(data, 'legacy') }, stdout: 'pipe', stderr: 'pipe' },
});
