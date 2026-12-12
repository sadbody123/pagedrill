import { expect, test, type Page } from '@playwright/test';
import { installDesktopFixture } from './desktop-fixture';

// These explicit bindings exercise the retained Wails compatibility UI. The
// separate HTTP suite verifies the new learning-pack workflow against Go.
async function installReader(page: Page, options = { losePracticeReply: false }) {
  await page.addInitScript(({ losePracticeReply }) => {
    const listeners = new Map<string, Set<(event: unknown) => void>>();
    const course = { id: 'reader-course', title: '可恢复的旧课程', plan_revision: 1, status: 'ready', mode: 'full', pptx_path: '', created_at: '2026-10-30', pages: [
      { id: 'first', title: '已经阅读的内容', order_index: 0, route_state: 'selected', completed: true, bullets: ['阅读完成与独立验证分别记录。'], concept_ids: [], evidence_refs: [{ document_id: 'source', content_unit_id: 'unit', document_title: '参考文档', heading: '原文位置', locator: { page: 2 }, excerpt: '可核对的原始资料', body: '可核对的原始资料', excerpt_hash: 'hash', score: 1 }] },
      { id: 'second', title: '可以继续阅读的内容', order_index: 1, route_state: 'selected', completed: false, bullets: ['仍然可以向前浏览。'], concept_ids: [], evidence_refs: [] },
    ] };
    let count = 0;
    Object.assign(window, { legacyPracticeCalls: 0, runtime: { EventsOn(name: string, callback: (event: unknown) => void) { const callbacks = listeners.get(name) || new Set(); callbacks.add(callback); listeners.set(name, callbacks); return () => callbacks.delete(callback); } }, go: { main: { App: {
      async Bootstrap() { return { app_name: 'PageDrill', version: 'test', model_ready: true, libraries: [], active_jobs: [], recent_jobs: [], learning_map: { concepts: [] } }; },
      async GetCourse() { return structuredClone(course); },
      async QueuePractice(input: { page_id: string }) {
        Object.assign(window, { legacyPracticeCalls: ++count });
        const id = 'practice-job-' + count;
        setTimeout(() => listeners.get('job.completed')?.forEach(callback => callback({ id, result: { id: 'practice-' + count, course_id: course.id, page_id: input.page_id, status: 'active', created_at: course.created_at, items: [{ id: 'numeric', item_type: 'numeric', stem: '估算值是多少？', concept_ids: [], evidence_refs: [], difficulty: .5 }] } })), 0);
        return { id, status: 'queued' };
      },
      async SubmitPractice(input: { practice_id: string; item_id: string; response: unknown; duration_ms: number }) {
        // Explicit Wails transport fixture, not a model or real Go acceptance.
        // Keep its committed request across reload to simulate a lost response.
        const key = 'fixture:legacy-practice-submission';
        const stored = sessionStorage.getItem(key);
        const original = stored ? JSON.parse(stored) : input;
        if (stored && JSON.stringify(original.response) !== JSON.stringify(input.response)) throw new Error('核对时改用了另一份答案');
        sessionStorage.setItem(key, JSON.stringify(original));
        const requests = JSON.parse(sessionStorage.getItem('fixture:legacy-practice-requests') || '[]') as unknown[];
        requests.push(input.response); sessionStorage.setItem('fixture:legacy-practice-requests', JSON.stringify(requests));
        if (losePracticeReply && !stored) throw new Error('测试夹具：原答案已保存，但传输回复丢失');
        return { grade: { item_id: input.item_id, correct: false, score: 0, confidence: 0, updates_bkt: false, status: 'unverified', grader_version: 'fixture-only', explanation: '测试夹具反馈，不是实际模型评分。' }, mastery: { concepts: [] } };
      },
    } } } });
  }, options);
}

test('completed legacy page can be revisited and browsed forward on a phone', async ({ page }) => {
  await installReader(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/course/reader-course');
  await expect(page.getByRole('button', { name: '已记录阅读完成' })).toBeDisabled();
  await expect(page.getByRole('button', { name: '下一页', exact: true })).toBeEnabled();
  await page.getByRole('button', { name: '下一页', exact: true }).click();
  await expect(page.getByRole('heading', { name: '可以继续阅读的内容' })).toBeVisible();
  await page.getByRole('button', { name: '上一页', exact: true }).click();
  await page.getByRole('button', { name: '下一页', exact: true }).click();
  await expect(page.getByRole('heading', { name: '可以继续阅读的内容' })).toBeVisible();
  await page.reload();
  await expect(page.getByLabel('当前章节')).toHaveValue('second');
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
});

test('legacy practice draft survives chapter changes and reload; source opens on a phone', async ({ page }) => {
  await installReader(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/course/reader-course');
  await page.getByRole('button', { name: '开始', exact: true }).click();
  await page.getByRole('spinbutton', { name: '数值答案' }).fill('0.25');
  await page.getByLabel('当前章节').selectOption('second');
  await page.getByLabel('当前章节').selectOption('first');
  await expect(page.getByRole('spinbutton', { name: '数值答案' })).toHaveValue('0.25');
  expect(await page.evaluate(() => (window as unknown as { legacyPracticeCalls: number }).legacyPracticeCalls)).toBe(1);
  await page.reload();
  await expect(page.getByRole('spinbutton', { name: '数值答案' })).toHaveValue('0.25');
  await page.getByRole('button', { name: '资料并排阅读', exact: true }).click();
  const source = page.getByRole('region', { name: '原始资料预览' });
  await expect(source).toBeVisible();
  await expect(source).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(source).toHaveCount(0);
  await expect(page.getByRole('button', { name: '资料并排阅读', exact: true })).toBeFocused();
  await expect(page.getByRole('spinbutton', { name: '数值答案' })).toHaveValue('0.25');
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
});

test('mobile legacy list retains route actions and native table semantics', async ({ page }) => {
  await installDesktopFixture(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/map');
  await page.getByRole('button', { name: '列表', exact: true }).click();
  await expect(page.getByRole('table')).toBeVisible();
  await expect(page.getByRole('columnheader', { name: '路线操作' })).toBeVisible();
  await page.getByRole('button', { name: '将损失函数加入学习路线' }).click();
  await expect(page.getByRole('status')).toContainText('概念已加入路线');
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
});

test('explicit legacy fixture: uncertain practice submission locks the original answer across navigation and reload', async ({ page }) => {
  await installReader(page, { losePracticeReply: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/course/reader-course');
  await page.getByRole('button', { name: '开始', exact: true }).click();
  const answer = page.getByRole('spinbutton', { name: '数值答案', exact: true });
  await answer.fill('0.25');
  await page.getByRole('button', { name: '提交答案', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('原答案已保存，但传输回复丢失');
  await expect(answer).toBeDisabled();
  await expect(answer).toHaveValue('0.25');
  await page.getByLabel('当前章节').selectOption('second');
  await page.getByLabel('当前章节').selectOption('first');
  await expect(answer).toBeDisabled();
  await page.reload();
  await expect(answer).toBeDisabled();
  await expect(answer).toHaveValue('0.25');
  await page.getByRole('button', { name: '核对提交状态', exact: true }).click();
  await expect(page.getByRole('status').filter({ hasText: '测试夹具反馈' })).toBeVisible();
  await expect(answer).toHaveValue('0.25');
  await expect(answer).toBeDisabled();
  expect(await page.evaluate(() => JSON.parse(sessionStorage.getItem('fixture:legacy-practice-requests') || '[]'))).toEqual(['0.25', '0.25']);
  await page.reload();
  await expect(page.getByRole('status').filter({ hasText: '测试夹具反馈' })).toBeVisible();
  await expect(answer).toHaveValue('0.25');
});

test('generation uses selected material, honest initial progress and persistent typed draft', async ({ page }) => {
  await page.addInitScript(() => {
    Object.assign(window, { go: { main: { App: {
      async Bootstrap() { return { app_name: 'PageDrill', model_ready: false, libraries: [{ id: 'first-library', name: '默认资料', unit_count: 0 }, { id: 'selected-library', name: '带入的资料', unit_count: 0 }], active_jobs: [], recent_jobs: [], learning_map: { concepts: [] } }; },
      async ResumeDiscovery() { return { session: { id: 'saved', goal: '验证证据', library_id: 'selected-library', titles: [], status: 'diagnostic', created_at: '2026-10-30', concepts: [] }, selected_title_id: 'title', duration_minutes: 30, diagnostic: { id: 'diagnostic', session_id: 'saved', status: 'active', items: [{ id: 'boolean-item', item_type: 'true_false', stem: '没有来源也能确认事实吗？', difficulty: .5, concept_ids: [], evidence_refs: [] }], answered_item_ids: [], pending_item_ids: ['boolean-item'], created_at: '2026-10-30' } }; },
    } } } });
  });
  await page.goto('/explore?library=selected-library');
  await expect(page.getByRole('combobox', { name: '资料范围' })).toHaveValue('selected-library');
  await expect(page.locator('.route-preview li').first()).not.toHaveClass(/done/);
  await expect(page.getByRole('button', { name: '分析概念与标题' })).toBeDisabled();
  await page.goto('/explore?session=saved');
  await page.getByRole('button', { name: '错误', exact: true }).click();
  await page.reload();
  await expect(page.getByRole('button', { name: '错误', exact: true })).toHaveAttribute('aria-pressed', 'true');
});

// Manually released Wails replies make navigation races deterministic. These
// fixtures test UI ownership only; real model/HTTP acceptance is a separate run.
async function installDelayedHome(page: Page, options = { holdResume: false, completedDiagnostic: false }) {
  await page.addInitScript(({ holdResume, completedDiagnostic }) => {
    const listeners = new Map<string, Set<(event: unknown) => void>>();
    const emit = (event: unknown) => listeners.get('job.completed')?.forEach(callback => callback(event));
    const course = { id: 'delayed-course', title: '后台完成的课程草稿', plan_revision: 1, status: 'ready', mode: 'full', pptx_path: '', created_at: '2026-10-30', pages: [{ id: 'page', title: '可以恢复的内容', order_index: 0, route_state: 'selected', completed: false, bullets: ['后台任务没有被取消。'], concept_ids: [], evidence_refs: [] }] };
    let goal = '已保存的旧学习目标';
    let resumeReleased = !holdResume;
    const resumeWaiters: Array<() => void> = [];
    const controls = {
      resumeCalls: 0, courseCalls: 0, cancelCalls: 0,
      releaseDiscovery() { emit({ id: 'delayed-discovery', result: { ...session(), titles: [{ id: 'queued-title', title: '队列返回的临时标题', score: .8, reason: '仅用于识别状态竞态' }] } }); },
      releaseCourse() { sessionStorage.setItem('fixture:home-course-ready', 'true'); emit({ id: 'delayed-course-job', result: course }); },
      releaseResume() { resumeReleased = true; resumeWaiters.splice(0).forEach(resolve => resolve()); },
    };
    function session() { return { id: 'saved', goal, library_id: 'library', status: 'titles_ready', created_at: '2026-10-30', concepts: [], titles: [{ id: 'title', title: '恢复后的候选标题', score: .8, reason: '使用服务器保存的状态' }] }; }
    Object.assign(window, { homeFixture: controls, runtime: { EventsOn(name: string, callback: (event: unknown) => void) { const callbacks = listeners.get(name) || new Set(); callbacks.add(callback); listeners.set(name, callbacks); return () => callbacks.delete(callback); } }, go: { main: { App: {
      async Bootstrap() { return { app_name: 'PageDrill', version: 'test', model_ready: true, model_label: 'Explicit delayed fixture', libraries: [{ id: 'library', name: '可用资料', unit_count: 4 }], active_jobs: [], recent_jobs: [], learning_map: { concepts: [] } }; },
      async QueueDiscovery(input: { goal: string }) { goal = input.goal; return { id: 'delayed-discovery', status: 'queued' }; },
      async QueueCourse() { controls.courseCalls++; return { id: 'delayed-course-job', status: 'queued' }; },
      async ResumeDiscovery() {
        controls.resumeCalls++;
        if (!resumeReleased) await new Promise<void>(resolve => resumeWaiters.push(resolve));
        return { session: session(), selected_title_id: 'title', duration_minutes: 30, course_id: sessionStorage.getItem('fixture:home-course-ready') ? course.id : '', diagnostic: completedDiagnostic ? { id: 'diagnostic', session_id: 'saved', status: 'completed', items: [], answered_item_ids: ['answered'], pending_item_ids: [], created_at: '2026-10-30' } : null };
      },
      async GetCourse() { return structuredClone(course); },
      async CancelJob() { controls.cancelCalls++; },
    } } } });
  }, options);
}

type HomeReply = 'releaseDiscovery' | 'releaseCourse' | 'releaseResume';
async function releaseHomeReply(page: Page, reply: HomeReply) {
  await page.evaluate(async name => {
    (window as unknown as { homeFixture: Record<HomeReply, () => void> }).homeFixture[name]();
    // Flush promise continuations and the resulting React navigation/render.
    await new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())));
  }, reply);
}

async function expectGoalControlsDisabled(page: Page) {
  await expect(page.getByRole('textbox', { name: '学习目标', exact: true })).toBeDisabled();
  await expect(page.getByRole('combobox', { name: '资料范围', exact: true })).toBeDisabled();
  await expect(page.getByRole('button', { name: '减少目标时长', exact: true })).toBeDisabled();
  await expect(page.getByRole('button', { name: '增加目标时长', exact: true })).toBeDisabled();
}

test('delayed discovery cannot reclaim navigation or overwrite a newer goal draft', async ({ page }) => {
  await installDelayedHome(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/explore?library=library');
  const goal = page.getByRole('textbox', { name: '学习目标', exact: true });
  await goal.fill('正在生成的旧目标');
  await page.getByRole('button', { name: '分析概念与标题', exact: true }).click();
  await expectGoalControlsDisabled(page);
  await page.getByRole('link', { name: '资料库', exact: true }).click();
  await page.getByRole('link', { name: /^使用这些资料学习/ }).click();
  await goal.fill('离开后输入的新目标');
  await releaseHomeReply(page, 'releaseDiscovery');
  await expect(page).toHaveURL(/\/explore\?library=library$/);
  await expect(goal).toHaveValue('离开后输入的新目标');
  await page.reload();
  await expect(goal).toHaveValue('离开后输入的新目标');
});

test('delayed course generation stays in the background after leaving and can be restored', async ({ page }) => {
  await installDelayedHome(page, { holdResume: false, completedDiagnostic: true });
  await page.goto('/explore?session=saved');
  await page.getByRole('button', { name: '生成个性化课程', exact: true }).click();
  await expectGoalControlsDisabled(page);
  await expect.poll(() => page.evaluate(() => (window as unknown as { homeFixture: { courseCalls: number } }).homeFixture.courseCalls)).toBe(1);
  await page.getByRole('link', { name: '资料库', exact: true }).click();
  await releaseHomeReply(page, 'releaseCourse');
  await expect(page).toHaveURL(/\/library$/);
  expect(await page.evaluate(() => (window as unknown as { homeFixture: { cancelCalls: number } }).homeFixture.cancelCalls)).toBe(0);
  await page.goto('/explore?session=saved');
  await expect(page).toHaveURL(/\/course\/delayed-course$/);
  await expect(page.getByRole('heading', { name: '可以恢复的内容', exact: true })).toBeVisible();
});

test('discovery-to-resume transition keeps inputs locked and uses one authoritative snapshot', async ({ page }) => {
  await installDelayedHome(page, { holdResume: true, completedDiagnostic: false });
  await page.goto('/explore?library=library');
  await page.getByRole('textbox', { name: '学习目标', exact: true }).fill('不会被中途编辑覆盖的目标');
  await page.getByRole('button', { name: '分析概念与标题', exact: true }).click();
  await releaseHomeReply(page, 'releaseDiscovery');
  await expect(page).toHaveURL(/\/explore\?session=saved$/);
  await expect.poll(() => page.evaluate(() => (window as unknown as { homeFixture: { resumeCalls: number } }).homeFixture.resumeCalls)).toBeGreaterThan(0);
  await expectGoalControlsDisabled(page);
  await expect(page.getByText('队列返回的临时标题', { exact: true })).toHaveCount(0);
  await releaseHomeReply(page, 'releaseResume');
  await expect(page.getByText('恢复后的候选标题', { exact: true })).toBeVisible();
  await expect(page.getByRole('textbox', { name: '学习目标', exact: true })).toBeEnabled();
  await expect(page.getByRole('textbox', { name: '学习目标', exact: true })).toHaveValue('不会被中途编辑覆盖的目标');
});

test('delayed resume cannot replace the global goal draft after leaving the session', async ({ page }) => {
  await installDelayedHome(page, { holdResume: true, completedDiagnostic: false });
  await page.goto('/explore?session=saved');
  await expectGoalControlsDisabled(page);
  await page.getByRole('link', { name: '资料库', exact: true }).click();
  await page.getByRole('link', { name: /^使用这些资料学习/ }).click();
  const goal = page.getByRole('textbox', { name: '学习目标', exact: true });
  await goal.fill('本次新的学习目标');
  await releaseHomeReply(page, 'releaseResume');
  await expect(page).toHaveURL(/\/explore\?library=library$/);
  await expect(goal).toHaveValue('本次新的学习目标');
  await page.reload();
  await expect(goal).toHaveValue('本次新的学习目标');
});
