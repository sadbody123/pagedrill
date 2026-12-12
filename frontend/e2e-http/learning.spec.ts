import { mkdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { test, expect, type Page, type TestInfo } from '@playwright/test';
import type { domainBootstrapState, learningpackAssessment as Assessment, learningpackPackage as Pack, learningpackProgress as Progress, learningpackSummary as Summary } from '../src/api/generated';

async function rpc<T>(page: Page, name: string, ...args: unknown[]): Promise<T> {
  return page.evaluate(async ({ name, args }) => {
    const session = await fetch('/api/session');
    if (!session.ok) throw new Error(await session.text());
    const { token } = await session.json();
    const response = await fetch('/api/rpc/' + name, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': token }, body: JSON.stringify({ args }) });
    if (!response.ok) throw new Error(await response.text());
    return response.json();
  }, { name, args });
}

async function noHorizontalOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
}

async function capture(page: Page, info: TestInfo, name: string) {
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: info.outputPath(name), fullPage: true });
  if (process.env.PAGEDRILL_UPDATE_SCREENSHOTS !== '1') return;
  mkdirSync(resolve('docs/images'), { recursive: true });
  await page.screenshot({ path: resolve('docs/images', name), fullPage: true });
}

const answers: Record<string, string> = {
  filter_1: 'SELECT name FROM people WHERE score >= 70',
  filter_2: 'SELECT name FROM people WHERE team_id = 1 AND score < 80',
  nulls_1: 'SELECT name FROM people WHERE score IS NULL',
  nulls_2: 'SELECT name FROM people WHERE score IS NOT NULL',
  joins_1: 'SELECT p.name, t.label FROM people p JOIN teams t ON p.team_id = t.id',
  joins_2: 'SELECT p.name, t.label FROM people p LEFT JOIN teams t ON p.team_id = t.id',
  aggregate_1: 'SELECT count(*) FROM people',
  aggregate_2: 'SELECT count(score) FROM people',
  having_1: 'SELECT team_id, count(*) FROM people GROUP BY team_id HAVING count(*) >= 2',
  having_2: 'SELECT team_id, count(score) FROM people GROUP BY team_id HAVING count(score) >= 2',
  ordering_1: 'SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC, id ASC',
  ordering_2: 'SELECT name FROM people ORDER BY id DESC LIMIT 2',
  filter_3: 'SELECT name FROM people WHERE score >= 60 AND score < 90',
  nulls_3: 'SELECT name FROM people WHERE team_id IS NULL',
  joins_3: 'SELECT p.name FROM people p LEFT JOIN teams t ON p.team_id = t.id WHERE t.id IS NULL',
  aggregate_3: 'SELECT team_id, count(*) FROM people GROUP BY team_id',
  having_3: 'SELECT team_id, sum(score) FROM people GROUP BY team_id HAVING sum(score) >= 100',
  ordering_3: 'SELECT name FROM people WHERE score IS NOT NULL ORDER BY score ASC, id ASC LIMIT 3',
  filter_4: 'SELECT name FROM people WHERE team_id = 2 AND score >= 50',
  nulls_4: 'SELECT name FROM people WHERE score IS NULL AND team_id = 2',
  joins_4: "SELECT p.name FROM people p JOIN teams t ON p.team_id = t.id WHERE t.label = 'Blue'",
  aggregate_4: 'SELECT team_id, count(score) FROM people GROUP BY team_id',
  having_4: 'SELECT team_id, avg(score) FROM people GROUP BY team_id HAVING avg(score) >= 60',
  ordering_4: 'SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC, id DESC LIMIT 3',
};

test('real Go/SQL learning: safe drafts, deliberate progression, evidence, exports and responsive layouts', async ({ page }, info) => {
  test.setTimeout(180_000);
  const pageErrors: string[] = [];
  page.on('pageerror', error => pageErrors.push(error.message));
  await page.goto('/');
  await expect(page.getByRole('heading', { name: '学习项目', exact: true })).toBeVisible();
  const bootstrap = await rpc<domainBootstrapState>(page, 'Bootstrap');
  expect(bootstrap.model_ready).toBe(false);
  const packs = await rpc<Summary[]>(page, 'ListPackages');
  const summary = packs.find(pack => pack.id === 'sql-foundations');
  expect(summary).toBeTruthy();
  const hash = summary!.hash;
  const pack = await rpc<Pack>(page, 'GetPackage', hash);
  const question = (id: string) => {
    const item = pack.questions?.find(item => item.id === id);
    if (!item) throw new Error('Missing real SQL question: ' + id);
    return item;
  };
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(page.getByRole('link', { name: 'PageDrill 首页' })).toBeVisible();
  await expect(page.getByRole('link', { name: '开始学习', exact: true })).toBeVisible();
  await expect(page.locator('.lp-evidence-trail [aria-current="step"]')).toContainText('前测');
  await capture(page, info, 'ui-real-projects.png');
  await page.setViewportSize({ width: 390, height: 844 });
  await noHorizontalOverflow(page);
  await capture(page, info, 'ui-real-projects-mobile.png');
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole('link', { name: '开始学习', exact: true }).click();
  await page.getByRole('button', { name: '开始前测', exact: true }).click();
  const editor = page.getByRole('textbox', { name: '你的 SQL 查询', exact: true });
  await expect(page.getByRole('heading', { name: question('filter_1').prompt, exact: true })).toBeVisible();
  await expect(page).toHaveURL(/phase=pretest/);
  const progressBefore = await rpc<Progress>(page, 'PackageProgress', hash);
  const pretest = progressBefore.assessments!.find(item => item.phase === 'pretest')!;
  expect(pretest.item_ids).toHaveLength(12);
  expect(pretest.responses ?? []).toHaveLength(0);
  const draft = Array.from({ length: 18 }, (_, i) => '-- 本机草稿 ' + (i + 1)).join('\n') + '\n' + answers.filter_1;

  await test.step('Draft survives actual navigation and reload without creating a response', async () => {
    await editor.fill(draft);
    const taskURL = page.url();
    await page.getByRole('link', { name: '返回项目', exact: true }).click();
    await page.getByRole('link', { name: '资料库', exact: true }).click();
    await expect(page).toHaveURL(/\/library/);
    await page.goto(taskURL);
    await expect(editor).toHaveValue(draft);
    await page.reload();
    await expect(editor).toHaveValue(draft);
    expect((await rpc<Assessment>(page, 'GetAssessment', pretest.id)).responses ?? []).toHaveLength(0);
  });

  await test.step('Four viewports and mobile data/phase dialogs preserve the current answer', async () => {
    for (const viewport of [{ width: 1280, height: 720 }, { width: 1440, height: 900 }, { width: 768, height: 1024 }, { width: 390, height: 844 }]) {
      await page.setViewportSize(viewport);
      await expect(page.getByRole('heading', { name: question('filter_1').prompt, exact: true })).toBeVisible();
      await expect(editor).toHaveValue(draft);
      await noHorizontalOverflow(page);
    }
    await editor.evaluate((element: HTMLTextAreaElement) => { element.setSelectionRange(10, 17); element.scrollTop = 40; });
    const editing = await editor.evaluate((element: HTMLTextAreaElement) => ({ start: element.selectionStart, end: element.selectionEnd, scroll: element.scrollTop }));
    await page.getByRole('tab', { name: '作答', exact: true }).focus();
    await page.keyboard.press('ArrowRight');
    await expect(page.getByRole('tab', { name: '示例数据', exact: true })).toBeFocused();
    await expect(page.getByRole('tab', { name: '示例数据', exact: true })).toHaveAttribute('aria-selected', 'true');
    const expand = page.getByRole('button', { name: '查看全部数据 →', exact: true }).first();
    await expand.click();
    const dialog = page.getByRole('dialog', { name: '全部示例数据', exact: true });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('table').first().locator('tbody tr')).toHaveCount(question('filter_1').example!.tables![0].rows!.length);
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expect(expand).toBeFocused();
    await page.getByRole('tab', { name: '示例数据', exact: true }).focus();
    await page.keyboard.press('Home');
    await expect(page.getByRole('tab', { name: '作答', exact: true })).toBeFocused();
    await expect(editor).toHaveValue(draft);
    expect(await editor.evaluate((element: HTMLTextAreaElement) => ({ start: element.selectionStart, end: element.selectionEnd, scroll: element.scrollTop }))).toEqual(editing);
    await page.getByRole('button', { name: /前测.*查看阶段/ }).click();
    const stages = page.getByRole('dialog', { name: '学习阶段', exact: true });
    await expect(stages.getByRole('button', { name: /七天复测/ })).toBeDisabled();
    await expect(stages.getByText('后测完成七天后', { exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(stages).toHaveCount(0);
    await editor.fill(answers.filter_1);
    await expect(page.getByRole('button', { name: '提交本题', exact: true })).toBeInViewport({ ratio: 1 });
    await capture(page, info, 'ui-real-mobile-answer.png');
    await page.setViewportSize({ width: 1280, height: 720 });
    await capture(page, info, 'ui-real-first-task.png');
  });

  await test.step('Lost HTTP response reconciles the real grade, preserves this question, and stays idempotent', async () => {
    // Fault injection loses only the HTTP reply. route.fetch executes the real Go scorer.
    await page.route('**/api/rpc/SubmitAssessment', async route => {
      const response = await route.fetch();
      expect(response.ok()).toBe(true);
      await route.abort('failed');
    }, { times: 1 });
    await page.getByRole('button', { name: '提交本题', exact: true }).focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('button', { name: '核对提交状态', exact: true })).toBeVisible();
    await expect(editor).toHaveValue(answers.filter_1);
    await expect(page.getByRole('button', { name: '提交本题', exact: true })).toBeDisabled();
    const committed = await rpc<Assessment>(page, 'GetAssessment', pretest.id);
    expect(committed.responses).toHaveLength(1);
    expect(committed.responses![0]).toMatchObject({ question_id: 'filter_1', answer: answers.filter_1, correct: true, hint_used: false, status: 'verified' });
    await page.getByRole('button', { name: '核对提交状态', exact: true }).click();
    await expect(editor).toHaveJSProperty('readOnly', true);
    await expect(page.getByRole('heading', { name: question('filter_1').prompt, exact: true })).toBeVisible();
    await expect(page).toHaveURL(/q=filter_1/);
    const replay = await rpc<Assessment>(page, 'SubmitAssessment', pretest.id, 'filter_1', 'SELECT 1', 1);
    expect(replay.responses).toEqual(committed.responses);
    await page.reload();
    await expect(editor).toHaveValue(answers.filter_1);
    await expect(editor).toHaveJSProperty('readOnly', true);
    await page.getByRole('button', { name: '下一题', exact: true }).focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/q=filter_2/);
    await expect(editor).toHaveValue('');
    await expect(page.getByRole('heading', { name: question('filter_2').prompt, exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: question('filter_2').prompt, exact: true })).toBeFocused();
  });

  await test.step('All twelve pretest questions are genuinely graded before practice unlocks', async () => {
    let state = await rpc<Assessment>(page, 'GetAssessment', pretest.id);
    for (const id of state.item_ids!) {
      if (state.responses?.some(response => response.question_id === id)) continue;
      state = await rpc<Assessment>(page, 'SubmitAssessment', state.id, id, answers[id], 1000);
      expect(state.responses!.find(response => response.question_id === id)).toMatchObject({ correct: true, hint_used: false, status: 'verified' });
    }
    expect(state.status).toBe('completed');
    expect(state.responses).toHaveLength(12);
    await page.goto('/');
    await expect(page.locator('.lp-evidence-trail [aria-current="step"]')).toContainText('补缺练习');
    await page.getByRole('link', { name: '继续学习', exact: true }).click();
    await expect(page.getByRole('button', { name: '开始补缺练习', exact: true })).toBeVisible();
    await page.goto(`/?pack=${hash}&view=learn&phase=pretest`);
    await page.getByRole('button', { name: '进入补缺练习', exact: true }).click();
    await expect(page).toHaveURL(/phase=practice/);
    await expect(page.getByRole('heading', { name: question('filter_3').prompt, exact: true })).toBeVisible();
  });

  await test.step('Practice output becomes stale on edit and formal result records assistance', async () => {
    await editor.fill(answers.filter_3);
    await page.getByRole('button', { name: '试运行', exact: true }).click();
    await expect(page.getByRole('status').filter({ hasText: '试运行通过，尚未提交' })).toBeVisible();
    await editor.fill(answers.filter_3 + '\n-- 修改后的答案');
    await expect(page.getByRole('status').filter({ hasText: '上次运行结果 · 答案已修改' })).toBeVisible();
    await expect(page.getByRole('status').filter({ hasText: '试运行通过，尚未提交' })).toHaveCount(0);
    await editor.fill(answers.filter_3);
    const currentTaskURL = page.url();
    let releaseReply!: () => void;
    let markReceived!: () => void;
    const heldReply = new Promise<void>(resolve => { releaseReply = resolve; });
    const requestReceived = new Promise<void>(resolve => { markReceived = resolve; });
    await page.route('**/api/rpc/SubmitAssessment', async route => {
      const response = await route.fetch();
      expect(response.ok()).toBe(true);
      markReceived();
      await heldReply;
      await route.fulfill({ response });
    }, { times: 1 });
    await page.getByRole('button', { name: '提交本题', exact: true }).click();
    await requestReceived;
    await page.getByRole('link', { name: '返回项目', exact: true }).click();
    await expect(page).toHaveURL(new RegExp('\\?pack=' + hash + '$'));
    const lateResponse = page.waitForResponse(response => response.url().endsWith('/api/rpc/SubmitAssessment'));
    releaseReply();
    await (await lateResponse).finished();
    // A late successful write must not force the user back into the abandoned task.
    await page.getByRole('button', { name: '查看来源与许可', exact: true }).click();
    await expect(page.getByRole('dialog', { name: '资料与来源', exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(new RegExp('\\?pack=' + hash + '$'));
    await page.goto(currentTaskURL);
    await expect(editor).toHaveJSProperty('readOnly', true);
    await expect(page.getByRole('status').filter({ hasText: '已记录 · 辅助后通过' })).toBeVisible();
    await expect(page).toHaveURL(/q=filter_3/);
    const state = await rpc<Assessment>(page, 'StartAssessment', hash, 'practice');
    expect(state.item_ids).toHaveLength(6);
    expect(state.responses).toHaveLength(1);
    expect(state.responses![0]).toMatchObject({ question_id: 'filter_3', correct: true, hint_used: true, status: 'verified' });
    await capture(page, info, 'ui-real-practice-feedback.png');
    let completed = state;
    for (const id of state.item_ids!) {
      if (completed.responses?.some(response => response.question_id === id)) continue;
      completed = await rpc<Assessment>(page, 'SubmitAssessment', state.id, id, answers[id], 1000);
      expect(completed.responses!.find(response => response.question_id === id)?.correct).toBe(true);
    }
    expect(completed.status).toBe('completed');
    expect(completed.responses).toHaveLength(6);
  });

  await test.step('Independent posttest, seven-day schedule, and report expose original evidence', async () => {
    let state = await rpc<Assessment>(page, 'StartAssessment', hash, 'posttest');
    expect(state.item_ids).toHaveLength(6);
    for (const id of state.item_ids!) {
      state = await rpc<Assessment>(page, 'SubmitAssessment', state.id, id, id === 'joins_4' ? 'SELECT 1' : answers[id], 1000);
      expect(state.responses!.find(response => response.question_id === id)).toMatchObject({ correct: id !== 'joins_4', hint_used: false, status: 'verified' });
    }
    expect(state.status).toBe('completed');
    expect(state.responses).toHaveLength(6);
    expect(Date.parse(state.due_at) - Date.parse(state.completed_at)).toBe(7 * 24 * 60 * 60 * 1000);
    expect(await rpc<Assessment[]>(page, 'DueReviews')).toEqual([]);
    await page.goto('/');
    await expect(page.getByText(/下次复测开放时间/)).toBeVisible();
    await expect(page.getByRole('link', { name: '查看项目', exact: true })).toBeVisible();
    const progress = await rpc<Progress>(page, 'PackageProgress', hash);
    expect(progress.skills!.find(skill => skill.id === 'joins')?.status).toBe('needs_practice');
    expect(progress.skills!.find(skill => skill.id === 'filter')?.status).toBe('posttest_passed');
    await page.goto(`/records?pack=${hash}`);
    const report = page.getByRole('region', { name: '项目学习记录', exact: true });
    await expect(report.getByRole('heading', { name: '独立后测已完成', exact: true })).toBeVisible();
    await report.getByRole('row', { name: /过滤记录/ }).getByRole('button', { name: '查看作答', exact: true }).click();
    const history = page.getByRole('region', { name: '技能作答详情', exact: true });
    await expect(history.getByRole('heading', { name: question('filter_1').prompt, exact: true })).toBeVisible();
    await expect(history.locator('pre').first()).toHaveText(answers.filter_1);
    await expect(history.getByText(/辅助使用：有/)).toBeVisible();
    await page.setViewportSize({ width: 1440, height: 900 });
    await capture(page, info, 'ui-real-learning-records.png');
    for (const viewport of [{ width: 390, height: 844 }, { width: 768, height: 1024 }, { width: 1280, height: 720 }]) { await page.setViewportSize(viewport); await noHorizontalOverflow(page); }
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole('button', { name: '更多', exact: true }).click();
    const more = page.getByRole('dialog', { name: '更多', exact: true });
    await more.getByRole('link', { name: '设置', exact: true }).click();
    await expect(page).toHaveURL(/\/settings/);
    await expect(more).not.toBeVisible();
    await page.goto(`/records?pack=${hash}`);
    const personalDownload = page.waitForEvent('download');
    await page.getByRole('button', { name: '导出个人记录', exact: true }).click();
    const personal = await personalDownload;
    const personalPath = info.outputPath('personal-learning-records.json'); await personal.saveAs(personalPath);
    const exportedProgress = JSON.parse(readFileSync(personalPath, 'utf8')) as Progress;
    expect(exportedProgress.hash).toBe(hash);
    expect(exportedProgress.assessments!.find(a => a.phase === 'pretest')!.responses![0].answer).toBe(answers.filter_1);
  });

  await test.step('Real learning-package download can be imported without duplicating the project or losing records', async () => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.goto(`/?pack=${hash}&view=learn&phase=posttest`);
    await expect(page.getByRole('heading', { name: '本阶段已完成', exact: true })).toBeVisible();
    await page.getByRole('button', { name: '项目更多操作', exact: true }).click();
    const archiveDownload = page.waitForEvent('download');
    await page.getByRole('dialog', { name: '项目操作', exact: true }).getByRole('button', { name: '导出学习包', exact: true }).click();
    const archive = await archiveDownload; const destination = info.outputPath('sql-foundations.zip'); await archive.saveAs(destination);
    expect(readFileSync(destination).subarray(0, 2).toString()).toBe('PK');
    await page.keyboard.press('Escape');
    await page.getByLabel('导入学习包文件', { exact: true }).setInputFiles(destination);
    await expect(page).toHaveURL(new RegExp('\\?pack=' + hash + '$'));
    await expect(page.getByRole('heading', { name: pack.title, exact: true })).toBeVisible();
    const imported = await rpc<Summary[]>(page, 'ListPackages');
    expect(imported.filter(pack => pack.hash === hash)).toHaveLength(1);
    const restored = await rpc<Progress>(page, 'PackageProgress', hash);
    expect(restored.assessments!.find(a => a.phase === 'posttest')!.responses).toHaveLength(6);
  });
  expect(pageErrors).toEqual([]);
});

test('API rejects requests from an unrelated origin', async ({ request }) => {
  const response = await request.get('/api/session', { headers: { Origin: 'https://other.example' } });
  expect(response.status()).toBe(403);
});

test('API connection failure displays recovery and never supplies a successful demo', async ({ page }) => {
  // Deliberately abort API traffic only; never intercept with fake successful responses.
  await page.route('**/api/**', route => route.abort('connectionrefused'));
  await page.goto('/');
  await expect(page.getByRole('alert').filter({ hasText: '暂时无法连接本地服务' })).toBeVisible();
  await expect(page.getByRole('link', { name: '开始学习', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: '提交本题', exact: true })).toHaveCount(0);
  await expect(page.locator('.lp-continue')).toHaveCount(0);
  await page.unroute('**/api/**');
  await page.getByRole('button', { name: '重试连接', exact: true }).click();
  await page.getByRole('button', { name: '重试读取', exact: true }).click();
  await expect(page.getByRole('link', { name: '项目详情', exact: true })).toBeVisible();
  await expect(page.getByRole('alert').filter({ hasText: '暂时无法连接本地服务' })).toHaveCount(0);
});
