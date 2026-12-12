import { readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, test, type Locator, type Page, type Response } from '@playwright/test';
import type { domainBootstrapState as Bootstrap, domainSettings as Settings, domainDiagnosticItem as Item, domainDiscoveryProgress as Discovery, domainCourseRecord as Course, domainResponseResult as AnswerResult, domainPracticeResult as PracticeResult, learningpackSummary as Summary, learningpackPackage as Pack, learningpackProgress as Progress, learningpackAssessment as Assessment } from '../src/api/generated';

async function rpc<T>(page: Page, name: string, ...args: unknown[]): Promise<T> {
  return page.evaluate(async ({ name, args }) => {
    const session = await fetch('/api/session');
    if (!session.ok) throw new Error('Session unavailable: ' + session.status);
    const { token } = await session.json();
    const response = await fetch('/api/rpc/' + name, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': token }, body: JSON.stringify({ args }) });
    if (!response.ok) throw new Error(await response.text());
    return response.json();
  }, { name, args });
}

// These are deliberately simple, legitimate inputs for engineering acceptance.
// They are not an answer key or evidence of a human's learning performance.
async function answerItem(scope: Locator, item: Item) {
  switch (item.item_type) {
    case 'single_choice': case 'multiple_choice':
      await scope.locator('.answer-options button,.practice-options button').first().click(); break;
    case 'true_false': await scope.getByRole('button', { name: '错误', exact: true }).click(); break;
    case 'numeric': await scope.getByRole('spinbutton', { name: '数值答案' }).fill('0'); break;
    case 'short_answer': await scope.getByRole('textbox', { name: '简答' }).fill('验收回答：NULL 使用 IS NULL；COUNT(*) 计行，COUNT(score) 忽略 NULL。需要结合题目再核对。'); break;
    default: throw new Error('UI cannot answer generated item type: ' + item.item_type);
  }
}

async function completedModelJob(page: Page, response: Promise<Response>) {
  const queued = await response;
  expect(queued.ok()).toBe(true);
  const { id } = await queued.json();
  await expect.poll(async () => {
    const reply = await page.request.get('/api/jobs/' + encodeURIComponent(id));
    expect(reply.ok()).toBe(true);
    const job = await reply.json();
    if (['failed', 'cancelled', 'blocked'].includes(job.status)) throw new Error('Real model job ' + job.status + ': ' + (job.error?.code ?? 'unknown'));
    return job.status;
  }, { timeout: 360_000, intervals: [750, 1500] }).toBe('completed');
}

test('live model: public material → diagnosis → course → practice → portable unverified learning draft', async ({ page }, info) => {
  const started = Date.now();
  const evidence: Record<string, unknown> = { startedAt: new Date().toISOString(), type: 'live-model-engineering-acceptance', outcomes: [], limitations: ['Automated legitimate answers, not human learning evidence', 'Generated keys and self-checks remain unverified', 'No physical mobile keyboard or screen-reader test'] };
  const outcomes = evidence.outcomes as Record<string, unknown>[];
  const pageErrors: string[] = [];
  page.on('pageerror', error => pageErrors.push(error.message));
  // Observe actual replies only; no route handlers or fabricated model results.
  const grades: AnswerResult[] = [];
  const practices: { items: Item[] }[] = [];
  page.on('response', async response => {
    try {
      if (response.ok() && response.url().endsWith('/rpc/SubmitResponse')) grades.push(await response.json());
      if (/\/api\/jobs\//.test(response.url()) && response.ok()) {
        const job = await response.json();
        if (job.status === 'completed' && job.result?.items?.length && job.result?.course_id) practices.push(job.result);
      }
    } catch { /* The UI is responsible for surfacing transport failures. */ }
  });
  try {
    await page.goto('/library');
    const bootstrap = await rpc<Bootstrap>(page, 'Bootstrap');
    expect(bootstrap.model_ready, 'Configure the real model in the isolated acceptance-server').toBe(true);
    evidence.model = bootstrap.model_label;
    const settings = await rpc<Settings>(page, 'GetSettings');
    evidence.generationOptions = { reasoningEffort: settings.reasoning_effort || 'provider-default', timeoutSeconds: settings.generation_timeout_seconds || 180 };
    let courseID = process.env.COURSE_GENERATOR_LIVE_RESUME_COURSE || '';
    const isResume = Boolean(courseID);
    if (!isResume) {
      await page.getByRole('textbox', { name: '新资料库名称' }).fill('SQL 真实模型验收 ' + Date.now());
      await page.getByRole('button', { name: '创建资料库', exact: true }).click();
      await expect(page.getByRole('link', { name: '使用这些资料学习 →', exact: true })).toBeVisible();
      const chooser = page.waitForEvent('filechooser');
      await page.getByRole('button', { name: '导入文件', exact: true }).click();
      await (await chooser).setFiles(['filter.md', 'null.md', 'count.md', 'join.md'].map(name => resolve('frontend/e2e-live/fixtures', name)));
      await expect(page.getByText('4 份文档', { exact: false }).first()).toBeVisible();
      const consent = page.getByRole('checkbox', { name: /允许云端处理必要摘录/ });
      // This controlled checkbox confirms state after the real async save.
      await consent.click();
      await expect(consent).toBeChecked();
      await page.getByRole('link', { name: '使用这些资料学习 →', exact: true }).click();
      await page.locator('textarea').fill('SQL NULL COUNT WHERE LEFT JOIN：根据材料掌握过滤、空值、计数与连接的区别');
      const discoveryJob = page.waitForResponse(response => response.url().endsWith('/rpc/QueueDiscovery'));
      await page.getByRole('button', { name: '分析概念与标题', exact: true }).click();
      await completedModelJob(page, discoveryJob);
      await expect(page.getByRole('heading', { name: '选择一条探索路径', exact: true })).toBeVisible();
      const sessionID = new URL(page.url()).searchParams.get('session');
      expect(sessionID).toBeTruthy();
      let progress = await rpc<Discovery>(page, 'ResumeDiscovery', sessionID);
      expect(progress.session.concepts?.length).toBeGreaterThan(0);
      expect(progress.session.titles?.length).toBe(3);
      evidence.sessionID = sessionID;
      outcomes.push({ stage: 'discovery', concepts: progress.session.concepts?.length, titles: progress.session.titles?.length, elapsedSeconds: (Date.now() - started) / 1000 });
      await page.locator('.title-table > button').first().click();
      const diagnosticJob = page.waitForResponse(response => response.url().endsWith('/rpc/QueueDiagnostic'));
      await page.getByRole('button', { name: '开始自适应前测', exact: true }).click();
      await completedModelJob(page, diagnosticJob);
      await expect(page.getByRole('heading', { name: /^前测 \d+ \/ \d+$/ })).toBeVisible();
      progress = await rpc<Discovery>(page, 'ResumeDiscovery', sessionID);
      const diagnostic = progress.diagnostic!;
      expect(diagnostic.items!.length).toBeGreaterThan(0);
      expect(diagnostic.items!.length).toBeLessThanOrEqual(12);
      const firstID = diagnostic.pending_item_ids![0];
      const first = diagnostic.items!.find(item => item.id === firstID)!;
      await answerItem(page.locator('.diagnostic-panel'), first);
      await page.reload();
      await expect(page.getByRole('heading', { name: /^前测 \d+ \/ \d+$/ })).toBeVisible();
      await expect(page.getByRole('button', { name: '提交并继续', exact: true })).toBeEnabled();
      for (let count = 0; count < 13; count++) {
        progress = await rpc<Discovery>(page, 'ResumeDiscovery', sessionID);
        if (progress.diagnostic?.status === 'completed') break;
        const item = progress.diagnostic!.items!.find(item => item.id === progress.diagnostic!.pending_item_ids![0])!;
        await expect(page.locator('.diagnostic-panel h3')).toHaveText(item.stem);
        if (count > 0) await answerItem(page.locator('.diagnostic-panel'), item);
        const reply = page.waitForResponse(response => response.url().endsWith('/rpc/SubmitResponse') && response.request().method() === 'POST');
        await page.getByRole('button', { name: '提交并继续', exact: true }).click();
        const response = await reply;
        expect(response.ok()).toBe(true);
        const result = await response.json() as AnswerResult;
        expect(result.grade.status).toBe('unverified');
        expect(result.grade.updates_bkt).toBe(false);
        if (result.diagnostic_complete) break;
      }
      await expect(page).toHaveURL(/\/course\//);
      courseID = new URL(page.url()).pathname.split('/').pop()!;
    } else {
      evidence.scope = 'resume-existing-course';
      await page.goto('/course/' + courseID);
    }
    let course = await rpc<Course>(page, 'GetCourse', courseID);
    expect(course.pages?.length).toBeGreaterThan(0);
    expect(course.pages?.every(item => item.evidence_refs?.length && item.bullets?.length)).toBe(true);
    expect(course.pages?.flatMap(item => item.evidence_refs ?? []).some(source => /^upload-\d/.test(source.document_title))).toBe(false);
    if (!isResume) expect(grades.length).toBeGreaterThan(0);
    outcomes.push({ stage: 'diagnostic-and-course', answers: grades.length, unverified: grades.every(item => item.grade.status === 'unverified' && !item.grade.updates_bkt), pages: course.pages?.length, elapsedSeconds: (Date.now() - started) / 1000 });
    evidence.courseID = courseID;
    await page.screenshot({ path: info.outputPath('live-generated-course.png'), fullPage: true });
    const pptxDownload = page.waitForEvent('download');
    await page.getByRole('button', { name: '打开个性化 PPTX', exact: true }).click();
    const pptxPath = info.outputPath('live-generated-course.pptx');
    await (await pptxDownload).saveAs(pptxPath);
    expect(readFileSync(pptxPath).subarray(0, 2).toString()).toBe('PK');
    await page.getByRole('button', { name: '资料并排阅读', exact: true }).click();
    await expect(page.getByRole('button', { name: '关闭资料预览', exact: true })).toBeVisible();
    await page.getByRole('button', { name: '关闭资料预览', exact: true }).click();
    const section = page.getByRole('region', { name: '本页练习', exact: true });
    const practiceJob = page.waitForResponse(response => response.url().endsWith('/rpc/QueuePractice'));
    await section.getByRole('button', { name: '开始', exact: true }).click();
    await completedModelJob(page, practiceJob);
    await expect(section.locator('.practice-question')).toBeVisible();
    await expect.poll(() => practices.length).toBeGreaterThan(0);
    const practice = practices.at(-1)!;
    await answerItem(section, practice.items[0]);
    await page.reload();
    await expect(section.getByRole('button', { name: '提交答案', exact: true })).toBeEnabled();
    // Execute a genuine Go submission, then lose only its HTTP reply. Reconcile
    // the persisted snapshot; never replace it with another answer's grade.
    let sentAnswer: unknown;
    await page.route('**/api/rpc/SubmitPractice', async route => {
      sentAnswer = route.request().postDataJSON().args[0].response;
      const result = await route.fetch();
      expect(result.ok()).toBe(true);
      await route.abort('failed');
    }, { times: 1 });
    await section.getByRole('button', { name: '提交答案', exact: true }).click();
    await expect(section.getByRole('button', { name: '核对提交状态', exact: true })).toBeVisible();
    await expect(section.locator('.practice-question button[aria-pressed],.practice-question input,.practice-question textarea').first()).toBeDisabled();
    await page.reload();
    const reconciliation = page.waitForResponse(response => response.url().endsWith('/rpc/SubmitPractice') && response.ok());
    await section.getByRole('button', { name: '核对提交状态', exact: true }).click();
    const reconciled = await reconciliation;
    expect(reconciled.request().postDataJSON().args[0].response).toEqual(sentAnswer);
    await expect(section.locator('.practice-result')).toBeVisible();
    const confirmed = await reconciled.json() as PracticeResult;
    expect(confirmed.grade.status).toBe('unverified');
    expect(confirmed.grade.updates_bkt).toBe(false);
    await page.reload();
    await expect(section.locator('.practice-result')).toBeVisible();
    await section.locator('.practice-result').scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath('live-practice-reconciled.png'), fullPage: true });
    // The chapter select is intentionally a mobile control. Its stored value
    // can be checked on desktop without waiting for a hidden ARIA control.
    const position = await page.locator('.legacy-chapter-select select').inputValue();
    if (!course.pages?.find(item => item.id === position)?.completed) await page.getByRole('button', { name: '标记已阅读', exact: true }).click();
    await expect(page.getByRole('button', { name: '已记录阅读完成', exact: true })).toBeDisabled();
    await page.reload();
    await expect(page.locator('.legacy-chapter-select select')).toHaveValue(position);
    await expect(page.getByRole('button', { name: '已记录阅读完成', exact: true })).toBeDisabled();
    const download = page.waitForEvent('download');
    await page.getByRole('button', { name: '导出学习包草稿', exact: true }).click();
    const draftPath = info.outputPath('live-learning-draft.zip');
    await (await download).saveAs(draftPath);
    expect(readFileSync(draftPath).subarray(0, 2).toString()).toBe('PK');
    await page.goto('/');
    await page.getByLabel('导入学习包文件', { exact: true }).setInputFiles(draftPath);
    await expect(page).toHaveURL(/\?pack=/);
    const packHash = new URL(page.url()).searchParams.get('pack')!;
    const packs = await rpc<Summary[]>(page, 'ListPackages');
    expect(packs.find(item => item.hash === packHash)?.reviewed).toBe(false);
    const pack = await rpc<Pack>(page, 'GetPackage', packHash);
    expect(pack.questions?.every(item => item.kind === 'self_check')).toBe(true);
    const json = JSON.stringify(pack);
    expect(json).not.toMatch(/[A-Za-z]:[\\/]|model-api-key|Authorization|Bearer /);
    expect(json).not.toContain('验收回答：');
    await page.getByRole('button', { name: '开始前测', exact: true }).click();
    await page.getByRole('textbox', { name: '你的解释', exact: true }).fill('验收自检：这是可携带草稿，不是经过验证的能力成绩。');
    await page.getByRole('button', { name: '提交本题', exact: true }).click();
    await expect(page.getByText('已记录 · 待验证', { exact: true })).toBeVisible();
    await page.reload();
    const record = await rpc<Progress>(page, 'PackageProgress', packHash);
    const response = record.assessments?.flatMap(a => a.responses ?? [])[0];
    expect(response?.status).toBe('unverified');
    expect(response?.correct).toBe(false);
    evidence.packHash = packHash;
    evidence.firstSelfCheckID = response?.question_id;
    // The first self-check is exercised through the UI above. Remaining draft
    // lifecycle cases use real RPC to avoid pretending these inputs are a
    // person's learning activity or retesting the same form dozens of times.
    const phaseCounts: Record<string, number> = {};
    for (const phase of ['pretest', 'practice', 'posttest']) {
      let assessment = await rpc<Assessment>(page, 'StartAssessment', packHash, phase);
      for (const id of assessment.item_ids ?? []) {
        if (assessment.responses?.some(response => response.question_id === id)) continue;
        assessment = await rpc<Assessment>(page, 'SubmitAssessment', assessment.id, id, '验收自检：保存我的解释，仍需审核。', 0);
      }
      expect(assessment.status).toBe('completed');
      expect(assessment.responses?.every(response => response.status === 'unverified' && !response.correct)).toBe(true);
      phaseCounts[phase] = assessment.responses?.length ?? 0;
    }
    await expect(rpc(page, 'StartAssessment', packHash, 'review_7d')).rejects.toThrow();
    const final = await rpc<Progress>(page, 'PackageProgress', packHash);
    expect(final.skills?.some(skill => /passed|assisted/.test(skill.status))).toBe(false);
    expect(final.assessments?.find(a => a.phase === 'posttest')?.due_at).toBeTruthy();
    outcomes.push({ stage: 'draft-lifecycle', phaseCounts, grading: 'unverified', independentPasses: 0, sevenDayReviewBlockedUntilDue: true, remainingAnswersVia: 'real RPC' });
    await page.goto(`/?pack=${packHash}&view=learn&phase=pretest&q=${response!.question_id}`);
    await expect(page.getByRole('textbox', { name: '你的解释', exact: true })).toHaveAttribute('readonly', '');
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
    await page.screenshot({ path: info.outputPath('live-draft-mobile.png'), fullPage: true });
    course = await rpc<Course>(page, 'GetCourse', courseID);
    expect(course.pages?.find(item => item.id === position)?.completed).toBe(true);
    outcomes.push({ stage: 'practice-export-import-self-check', practiceUnverified: true, originalPageRestored: true, packHash, importedQuestions: pack.questions?.length, privateAnswersExcluded: true });
    expect(pageErrors).toEqual([]);
    evidence.status = 'passed';
  } catch (error) {
    evidence.status = 'failed';
    // Do not serialize arbitrary error objects, headers, settings or endpoints.
    evidence.failure = error instanceof Error ? error.message.slice(0, 1200) : 'Unknown acceptance error';
    throw error;
  } finally {
    evidence.elapsedSeconds = (Date.now() - started) / 1000;
    writeFileSync(info.outputPath('evidence.json'), JSON.stringify(evidence, null, 2));
  }
});
