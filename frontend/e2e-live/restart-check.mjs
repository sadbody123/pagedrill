import fs from 'node:fs';
import crypto from 'node:crypto';
import { chromium, expect } from '@playwright/test';

const root = process.cwd().replaceAll('\\', '/') + '/';
if (process.argv.includes('--capture')) {
  const response = await fetch('http://127.0.0.1:17378/api/session');
  if (!response.ok) throw new Error('Acceptance service is unavailable');
  const { token } = await response.json();
  fs.mkdirSync(root + '.cache/live-model-acceptance', { recursive: true });
  fs.writeFileSync(root + '.cache/live-model-acceptance/before-restart.json', JSON.stringify({ serverFingerprint: crypto.createHash('sha256').update(token).digest('hex') }));
  console.log('Captured the server fingerprint. Stop and restart the acceptance process with the same data directory, then run this command without --capture.');
  process.exit(0);
}
const evidence = JSON.parse(fs.readFileSync(root + 'test-results/live/model-journey-live-model-p-c03f0-e-unverified-learning-draft/evidence.json', 'utf8'));
if (evidence.status !== 'passed' || evidence.scope) throw new Error('A full fresh live-model pass is required before restart verification');
const before = JSON.parse(fs.readFileSync(root + '.cache/live-model-acceptance/before-restart.json', 'utf8'));
const browser = await chromium.launch({ headless: true });
const page = await browser.newPage({ viewport: { width: 390, height: 844 } });
async function rpc(name, ...args) {
  return page.evaluate(async ({ name, args }) => {
    const { token } = await (await fetch('/api/session')).json();
    const response = await fetch('/api/rpc/' + name, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': token }, body: JSON.stringify({ args }) });
    if (!response.ok) throw new Error('RPC failed: ' + name + ' ' + response.status);
    return response.json();
  }, { name, args });
}
try {
  await page.goto('http://127.0.0.1:17378/');
  const session = await (await page.request.get('http://127.0.0.1:17378/api/session')).json();
  const fingerprint = crypto.createHash('sha256').update(session.token).digest('hex');
  expect(fingerprint).not.toBe(before.serverFingerprint);
  const progress = await rpc('PackageProgress', evidence.packHash);
  const phaseCounts = {};
  for (const phase of ['pretest', 'practice', 'posttest']) {
    const assessment = progress.assessments.find(a => a.phase === phase);
    expect(assessment.status).toBe('completed');
    expect(assessment.responses.every(r => r.status === 'unverified' && !r.correct)).toBe(true);
    phaseCounts[phase] = assessment.responses.length;
  }
  const expected = evidence.outcomes.find(o => o.stage === 'draft-lifecycle').phaseCounts;
  expect(phaseCounts).toEqual(expected);
  const answer = progress.assessments.flatMap(a => a.responses || []).find(r => r.question_id === evidence.firstSelfCheckID).answer;
  await page.goto(`http://127.0.0.1:17378/?pack=${evidence.packHash}&view=learn&phase=pretest&q=${evidence.firstSelfCheckID}`);
  const editor = page.getByRole('textbox', { name: '你的解释', exact: true });
  await expect(editor).toHaveAttribute('readonly', '');
  await expect(editor).toHaveValue(answer);
  await page.screenshot({ path: root + '.cache/live-model-acceptance/after-restart.png', fullPage: true });
  const course = await rpc('GetCourse', evidence.courseID);
  const read = course.pages.find(p => p.completed);
  expect(read).toBeTruthy();
  await page.goto(`http://127.0.0.1:17378/course/${evidence.courseID}?page=${read.id}`);
  await expect(page.getByRole('button', { name: '已记录阅读完成', exact: true })).toBeDisabled();
  await expect(page.locator('.legacy-chapter-select select')).toHaveValue(read.id);
  const list = await rpc('ListCourses');
  expect(list.find(c => c.id === evidence.courseID).pages.length).toBe(course.pages.length);
  await page.goto('http://127.0.0.1:17378/history');
  await expect(page.locator('a[href="/course/' + evidence.courseID + '"]')).toBeVisible();
  const result = { executedAt: new Date().toISOString(), status: 'passed', serverInstanceChanged: true, newBrowserContext: true, sameDataDirectory: true, phaseCounts, originalAnswerRestoredReadOnly: true, courseReadingPositionRestored: true, actualCourseListAndHistoryUIResponsive: true, courseID: evidence.courseID, packHash: evidence.packHash };
  fs.writeFileSync(root + '.cache/live-model-acceptance/restart-evidence.json', JSON.stringify(result, null, 2));
  console.log(JSON.stringify(result));
} finally { await browser.close(); }
