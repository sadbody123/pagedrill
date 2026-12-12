import { defineConfig } from '@playwright/test';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const data=mkdtempSync(join(tmpdir(),'course-learning-http-'));
export default defineConfig({
 testDir:'./frontend/e2e-http',testIgnore:'**/mobile.spec.ts',outputDir:'./test-results/http',fullyParallel:false,workers:1,timeout:90_000,
 use:{baseURL:'http://127.0.0.1:17374',reducedMotion:'reduce',trace:'retain-on-failure',screenshot:'only-on-failure'},
 reporter:[['list']],
 webServer:{command:'go run ./cmd/server serve --addr 127.0.0.1:17374',url:'http://127.0.0.1:17374/api/session',reuseExistingServer:false,timeout:120_000,env:{COURSE_GENERATOR_DATA_DIR:join(data,'app'),COURSE_GENERATOR_LEGACY_DIR:join(data,'legacy')},stdout:'pipe',stderr:'pipe'},
});
