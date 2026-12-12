import { execFileSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve, join, dirname } from 'node:path';
import { chromium, expect, test, type Page, type APIRequestContext } from '@playwright/test';
import type { learningpackAssessment as Assessment, learningpackSummary as Summary } from '../src/api/generated';

// These are browser-engine touch emulations; no real OS keyboard or screen reader is claimed.
test.use({ isMobile: true, hasTouch: true, viewport: { width: 390, height: 844 }, deviceScaleFactor: 1 });
const axePath = process.env.COURSE_UI_AXE_PATH || resolve('.cache/mobile-tools/package/axe.min.js');
const axeVersion = '4.14.0';
const longTitle = 'SQL 技术学习项目：' + '包含长标题与复杂资料的可运行学习任务'.repeat(6);
const wideName = 'Synthetic_name_' + 'without_breaks_'.repeat(18);
let longHash = '';

async function serverRPC<T>(request: APIRequestContext, name: string, ...args: unknown[]): Promise<T> {
  const session = await request.get('/api/session'); expect(session.ok()).toBe(true);
  const { token } = await session.json();
  const response = await request.post('/api/rpc/' + name, { headers: { 'X-CSRF-Token': token }, data: { args } });
  expect(response.ok(), await response.text()).toBe(true);
  return response.json();
}

async function openQuestion(page: Page, request: APIRequestContext, hash: string) {
  const assessment = await serverRPC<Assessment>(request, 'StartAssessment', hash, 'pretest');
  const id = assessment.item_ids!.find(id => !assessment.responses?.some(response => response.question_id === id)) || assessment.item_ids![0];
  await page.goto(`/?pack=${hash}&view=learn&phase=pretest&q=${id}`);
  await expect(page.getByRole('textbox', { name: '你的 SQL 查询', exact: true })).toBeVisible();
  return assessment;
}

async function assertPageFits(page: Page) {
  const metrics = await page.evaluate(() => ({ width: innerWidth, document: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
  const overflow = metrics.document > metrics.client + 1 ? await page.evaluate(() => Array.from(document.querySelectorAll('body *')).map(element => {
    const box = element.getBoundingClientRect();
    return { tag: element.tagName, className: element.className, right: Math.round(box.right), width: Math.round(box.width), scroll: element.scrollWidth, client: element.clientWidth, display: getComputedStyle(element).display, overflowX: getComputedStyle(element).overflowX, text: element.textContent?.slice(0, 70) };
  }).filter(box => box.width > 0 && (box.right > document.documentElement.clientWidth + 1 || box.scroll > box.client + 1 && box.overflowX === 'visible')).slice(0, 12)) : [];
  const current = await page.evaluate(() => ({ width: innerWidth, document: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
  expect(metrics.document, JSON.stringify({ ...metrics, current, overflow })).toBeLessThanOrEqual(metrics.client + 1);
}

test.beforeAll(async ({ request }) => {
  if (!existsSync(axePath)) {
    if (process.env.COURSE_UI_AXE_PATH) throw new Error('COURSE_UI_AXE_PATH does not exist: ' + axePath);
    mkdirSync(resolve('.cache/mobile-tools'), { recursive: true });
    // Pinned audit tooling stays in the ignored cache, outside application dependencies.
    const npmCLI = process.env.npm_execpath ? join(dirname(process.env.npm_execpath), 'npm-cli.js') : join(dirname(process.execPath), 'node_modules/npm/bin/npm-cli.js');
    if (!existsSync(npmCLI)) throw new Error('Run mobile acceptance through npm/npx to bootstrap axe-core, or set COURSE_UI_AXE_PATH for an offline audit script.');
    execFileSync(process.execPath, [npmCLI, 'pack', 'axe-core@' + axeVersion, '--pack-destination', '.cache/mobile-tools', '--silent'], { cwd: resolve('.'), timeout: 120_000, windowsHide: true, stdio: 'pipe' });
    execFileSync('tar', ['-xzf', '.cache/mobile-tools/axe-core-' + axeVersion + '.tgz', '-C', '.cache/mobile-tools'], { cwd: resolve('.'), timeout: 30_000, windowsHide: true, stdio: 'pipe' });
    if (!existsSync(axePath)) throw new Error('axe-core bootstrap did not produce the audit script');
  }
  // A real user-editable package, rehashed by the same Go CLI and imported via HTTP.
  mkdirSync(resolve('.cache'), { recursive: true });
  const folder = mkdtempSync(resolve('.cache/mobile-content-'));
  cpSync(resolve('examples/sql-foundations'), folder, { recursive: true });
  const manifestPath = join(folder, 'manifest.json');
  const content = JSON.parse(readFileSync(manifestPath, 'utf8'));
  content.id = 'ui-mobile-long-content'; content.title = longTitle;
  content.description = '用于移动布局验收的人工合成资料，不代表真实学生成绩。' + '保留完整条件、来源和可修改内容。'.repeat(16);
  content.questions[0].prompt += ' 详细条件：' + '请保留重复记录与缺失值，按要求返回完整结果。'.repeat(10);
  content.questions[0].fixtures[0].tables[0].rows[0][1] = wideName;
  writeFileSync(join(folder, 'lessons/filter.md'), '# 过滤记录\n\n' + Array.from({ length: 28 }, (_, index) => `## 阅读段落 ${index + 1}\n\n这是用于阅读布局检查的长内容。SELECT 决定列，WHERE 筛选记录。\n\n\`SELECT name FROM people WHERE score >= 70;\`\n`).join('\n'));
  writeFileSync(manifestPath, JSON.stringify(content));
  execFileSync('go', ['run', './cmd/server', 'pack', 'rehash', folder], { cwd: resolve('.'), env: { ...process.env, COURSE_GENERATOR_DATA_DIR: join(folder, 'cli-data'), COURSE_GENERATOR_LEGACY_DIR: join(folder, 'cli-legacy') }, timeout: 120_000, windowsHide: true, stdio: 'pipe' });
  const session = await request.get('/api/session'); const { token } = await session.json();
  const imported = await request.post('/api/packages/import', { headers: { 'X-CSRF-Token': token, 'Content-Type': 'application/json' }, data: readFileSync(manifestPath) });
  expect(imported.ok(), await imported.text()).toBe(true);
  longHash = (await imported.json() as Summary).hash;
});

test('touch widths, landscape, long content, table scrolling and modal focus stay usable', async ({ page, request, browserName }, info) => {
  const pageErrors: string[] = []; page.on('pageerror', error => pageErrors.push(error.message));
  await openQuestion(page, request, longHash);
  const editor = page.getByRole('textbox', { name: '你的 SQL 查询', exact: true });
  const sql = 'SELECT name\nFROM people\nWHERE score >= 70;';
  await editor.fill(sql);
  const touchMetadata = await page.evaluate(() => ({ maxTouchPoints: navigator.maxTouchPoints, coarsePointer: matchMedia('(pointer: coarse)').matches, touchEventAPI: typeof TouchEvent !== 'undefined' }));
  writeFileSync(info.outputPath('touch-engine-capabilities.json'), JSON.stringify({ browserName, ...touchMetadata }, null, 2));
  await info.attach('touch-engine-capabilities', { body: JSON.stringify({ browserName, ...touchMetadata }, null, 2), contentType: 'application/json' });
  if (browserName === 'chromium') { expect(touchMetadata.maxTouchPoints).toBeGreaterThan(0); expect(touchMetadata.coarsePointer).toBe(true); }
  // Windows WebKit can report maxTouchPoints=0 even when its touch input dispatches.
  // Verify actual delivered touch events instead of overwriting navigator properties.
  await page.evaluate(() => { (window as unknown as { acceptanceTouches: number }).acceptanceTouches = 0; document.addEventListener('touchstart', () => { (window as unknown as { acceptanceTouches: number }).acceptanceTouches++; }, { passive: true }); });
  await page.getByRole('tab', { name: '示例数据', exact: true }).tap();
  const deliveredTouchStarts = await page.evaluate(() => (window as unknown as { acceptanceTouches: number }).acceptanceTouches);
  expect(deliveredTouchStarts).toBeGreaterThan(0);
  writeFileSync(info.outputPath('touch-engine-capabilities.json'), JSON.stringify({ browserName, ...touchMetadata, deliveredTouchStarts }, null, 2));
  await page.getByRole('tab', { name: '作答', exact: true }).tap();
  for (const viewport of [{ width: 320, height: 740 }, { width: 360, height: 800 }, { width: 390, height: 844 }, { width: 430, height: 932 }, { width: 844, height: 390 }]) {
    await page.setViewportSize(viewport);
    await assertPageFits(page);
    await expect(editor).toHaveValue(sql);
    await editor.scrollIntoViewIfNeeded();
    await expect(editor).toBeInViewport();
    await page.getByRole('button', { name: '提交本题', exact: true }).scrollIntoViewIfNeeded();
    await expect(page.getByRole('button', { name: '提交本题', exact: true })).toBeInViewport();
    await expect(page.getByRole('link', { name: '跳到主要内容', exact: true })).not.toBeInViewport();
    // Start full-document captures at the top so off-viewport fixed UI is not composited mid-page.
    await page.evaluate(() => scrollTo(0, 0));
    await page.screenshot({ path: info.outputPath(`touch-${viewport.width}x${viewport.height}.png`), fullPage: true });
  }
  await page.setViewportSize({ width: 320, height: 740 });
  await page.getByRole('tab', { name: '示例数据', exact: true }).tap();
  const scroller = page.getByLabel('people 示例数据', { exact: true });
  expect(await scroller.evaluate(element => element.scrollWidth > element.clientWidth)).toBe(true);
  await scroller.evaluate(element => { element.scrollLeft = element.scrollWidth; });
  expect(await scroller.evaluate(element => element.scrollLeft)).toBeGreaterThan(0);
  await assertPageFits(page);
  const expand = page.getByRole('button', { name: '查看全部数据 →', exact: true }).first();
  await expand.tap();
  const dialog = page.getByRole('dialog', { name: '全部示例数据', exact: true });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText(wideName, { exact: true })).toBeVisible();
  const bounds = await dialog.boundingBox();
  expect(bounds!.width).toBeLessThanOrEqual(320);
  expect(bounds!.height).toBeLessThanOrEqual(740);
  expect(bounds!.x).toBeGreaterThanOrEqual(0); expect(bounds!.y).toBeGreaterThanOrEqual(0);
  await page.screenshot({ path: info.outputPath('touch-data-dialog-320.png') });
  await page.keyboard.press('Tab');
  expect(await page.evaluate(() => Boolean(document.activeElement?.closest('dialog')))).toBe(true);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0); await expect(expand).toBeFocused();
  const focus = await expand.evaluate(element => { const style = getComputedStyle(element); return { visible: element.matches(':focus-visible'), outline: style.outlineStyle, width: parseFloat(style.outlineWidth), shadow: style.boxShadow }; });
  expect(focus.visible).toBe(true);
  expect(focus.outline !== 'none' && focus.width >= 2 || focus.shadow !== 'none').toBe(true);
  await page.getByRole('tab', { name: '作答', exact: true }).tap();
  await expect(editor).toHaveValue(sql);
  await editor.tap();
  // Browser viewport contraction checks available space; it does not emulate a native keyboard.
  await page.setViewportSize({ width: 320, height: 380 });
  await editor.scrollIntoViewIfNeeded(); await expect(editor).toBeInViewport();
  await expect(editor).toBeFocused(); await assertPageFits(page);
  await page.setViewportSize({ width: 320, height: 740 });
  await page.getByRole('tab', { name: '讲解与来源', exact: true }).tap();
  await page.getByRole('dialog', { name: '查看讲解会记录辅助', exact: true }).getByRole('button', { name: '使用提示并阅读讲解', exact: true }).tap();
  await expect(page).toHaveURL(/view=read/);
  const lastSection = page.getByRole('heading', { name: '阅读段落 28', exact: true });
  await lastSection.scrollIntoViewIfNeeded(); await expect(lastSection).toBeInViewport();
  await assertPageFits(page);
  await page.screenshot({ path: info.outputPath('long-reading-last-section.png') });
  await page.getByRole('button', { name: '资料与来源', exact: true }).tap();
  await expect(page.getByRole('dialog', { name: '资料与来源', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: '返回作答', exact: true }).tap();
  await expect(editor).toHaveValue(sql);
  expect(pageErrors).toEqual([]);
});

test('axe WCAG checks use the live touch UI, including expanded data and focused controls', async ({ page, request }, info) => {
  const reports: unknown[] = [];
  async function audit(name: string) {
    const originalViewport = page.viewportSize()!;
    for (const viewport of [{ width: 320, height: 740 }, { width: 360, height: 800 }, { width: 390, height: 844 }, { width: 430, height: 932 }, { width: 844, height: 390 }]) {
      await page.setViewportSize(viewport); await assertPageFits(page);
      for (const dialog of await page.getByRole('dialog').all()) {
        if (!await dialog.isVisible()) continue;
        const bounds = await dialog.boundingBox();
        expect(bounds!.width, name + ' dialog width').toBeLessThanOrEqual(viewport.width);
        expect(bounds!.height, name + ' dialog height').toBeLessThanOrEqual(viewport.height);
        expect(bounds!.x, name + ' dialog left').toBeGreaterThanOrEqual(0);
        expect(bounds!.y, name + ' dialog top').toBeGreaterThanOrEqual(0);
        expect(bounds!.x + bounds!.width, name + ' dialog right').toBeLessThanOrEqual(viewport.width + 1);
        expect(bounds!.y + bounds!.height, name + ' dialog bottom').toBeLessThanOrEqual(viewport.height + 1);
      }
    }
    await page.setViewportSize(originalViewport);
    if (name === 'help-dialog') {
      await page.screenshot({ path: info.outputPath('help-dialog.png') });
      const clipping = await page.getByRole('dialog', { name: '从这里开始', exact: true }).evaluate(dialog => ({
        viewport: { width: innerWidth, height: innerHeight }, dialog: dialog.getBoundingClientRect().toJSON(), scrollTop: dialog.scrollTop, scrollHeight: dialog.scrollHeight, clientHeight: dialog.clientHeight,
        paragraphs: Array.from(dialog.querySelectorAll('p')).map(paragraph => ({ box: paragraph.getBoundingClientRect().toJSON(), color: getComputedStyle(paragraph).color, background: getComputedStyle(dialog).backgroundColor })),
      }));
      writeFileSync(info.outputPath('help-contrast-review.json'), JSON.stringify(clipping, null, 2));
    }
    const popupRelations = await page.evaluate(() => Array.from(document.querySelectorAll('[aria-haspopup="dialog"][aria-controls]')).map(control => {
      const id = control.getAttribute('aria-controls')!; const target = document.getElementById(id);
      return { id, present: Boolean(target), dialog: target?.tagName === 'DIALOG', open: target instanceof HTMLDialogElement && target.open };
    }));
    expect(popupRelations.every(relation => relation.present && relation.dialog)).toBe(true);
    // DevTools test instrumentation does not change the application's script-src policy.
    await page.evaluate(readFileSync(axePath, 'utf8'));
    const result = await page.evaluate(async () => {
      const axe = (window as unknown as { axe: { run: (context: Document, options: unknown) => Promise<{ violations: Array<{ id: string; impact: string; nodes: unknown[] }>; incomplete: unknown[]; testEngine: unknown }> } }).axe;
      return axe.run(document, { runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'] } });
    });
    reports.push({ name, popupRelations, ...result });
    writeFileSync(info.outputPath(`axe-${name}.json`), JSON.stringify({ popupRelations, ...result }, null, 2));
    await info.attach(`axe-${name}`, { body: JSON.stringify(result, null, 2), contentType: 'application/json' });
    expect.soft(result.violations.map(v => ({ id: v.id, impact: v.impact, nodes: v.nodes })), name).toEqual([]);
  }
  await page.goto('/'); await expect(page.getByRole('heading', { name: '学习项目', exact: true })).toBeVisible();
  await audit('projects');
  const more = page.getByRole('button', { name: '更多', exact: true });
  await more.tap();
  await expect(page.getByRole('dialog', { name: '更多', exact: true })).toBeVisible(); await audit('more-dialog');
  await page.keyboard.press('Escape');
  await expect(more).toBeFocused();
  await more.tap();
  await page.getByRole('dialog', { name: '更多', exact: true }).getByRole('button', { name: '帮助与反馈', exact: true }).tap();
  await expect(page.getByRole('dialog', { name: '从这里开始', exact: true })).toBeVisible(); await audit('help-dialog');
  await page.keyboard.press('Escape');
  await expect(more).toBeFocused();
  await openQuestion(page, request, longHash); await audit('answer');
  await page.getByRole('tab', { name: '示例数据', exact: true }).tap();
  await page.getByRole('button', { name: '查看全部数据 →', exact: true }).first().tap();
  await expect(page.getByRole('dialog', { name: '全部示例数据', exact: true })).toBeVisible(); await audit('data-dialog');
  await page.keyboard.press('Escape');
  await page.getByRole('tab', { name: '讲解与来源', exact: true }).tap();
  await page.getByRole('dialog', { name: '查看讲解会记录辅助', exact: true }).getByRole('button', { name: '使用提示并阅读讲解', exact: true }).tap();
  await expect(page.getByRole('heading', { name: '过滤记录', exact: true })).toBeVisible(); await audit('reading');
  await page.goto(`/records?pack=${longHash}`);
  await expect(page.getByRole('table', { name: '各项技能的作答证据', exact: true })).toBeVisible(); await audit('records');
  await page.goto('/library'); await expect(page.getByRole('heading', { name: '资料库', exact: true })).toBeVisible(); await audit('library');
  await page.goto('/settings'); await expect(page.getByRole('heading', { name: '设置', exact: true })).toBeVisible(); await audit('settings');
  await page.getByRole('combobox', { name: '提供方', exact: true }).selectOption('openai-compatible');
  for (const details of await page.locator('details').all()) {
    if (!await details.evaluate(element => (element as HTMLDetailsElement).open)) await details.locator('summary').tap();
  }
  await audit('settings-expanded');
  await info.attach('axe-combined', { body: JSON.stringify(reports, null, 2), contentType: 'application/json' });
  writeFileSync(info.outputPath('axe-combined.json'), JSON.stringify(reports, null, 2));
});

test('Chromium native browser zoom is 200 percent and reflows the real UI', async ({ browserName, baseURL, request }, info) => {
  test.skip(browserName !== 'chromium', 'chrome.tabs native full-page zoom is Chromium-specific; WebKit touch/reflow and axe run separately.');
  const origin = new URL(baseURL!).origin;
  const folder = mkdtempSync(resolve('.cache/mobile-zoom-'));
  const extension = join(folder, 'extension'); mkdirSync(extension);
  writeFileSync(join(extension, 'manifest.json'), JSON.stringify({ manifest_version: 3, name: 'Isolated acceptance zoom', version: '1.0', permissions: ['tabs'], host_permissions: [new URL(origin).protocol + '//' + new URL(origin).hostname + '/*'], background: { service_worker: 'background.js' } }));
  writeFileSync(join(extension, 'background.js'), 'chrome.runtime.onInstalled.addListener(() => {});');
  const context = await chromium.launchPersistentContext(join(folder, 'profile'), { channel: 'chromium', headless: true, viewport: null, deviceScaleFactor: undefined, isMobile: false, hasTouch: false, args: ['--window-size=1280,900', '--disable-extensions-except=' + extension, '--load-extension=' + extension] });
  try {
    const worker = context.serviceWorkers()[0] || await context.waitForEvent('serviceworker');
    const page = context.pages()[0] || await context.newPage();
    await page.goto(baseURL!);
    async function applyNativeZoom() {
      return worker.evaluate(async (targetOrigin: string) => {
        const api = (globalThis as unknown as { chrome: { tabs: { query: (query: unknown) => Promise<Array<{ id: number; url: string }>>; getZoom: (id: number) => Promise<number>; setZoomSettings: (id: number, settings: unknown) => Promise<void>; setZoom: (id: number, zoom: number) => Promise<void> } } }).chrome;
        const tabs = await api.tabs.query({ active: true }); const tab = tabs.find(tab => tab.url?.startsWith(targetOrigin + '/'));
        if (!tab) throw new Error('Isolated test tab is unavailable');
        await api.tabs.setZoomSettings(tab.id, { mode: 'automatic', scope: 'per-tab' });
        await api.tabs.setZoom(tab.id, 2);
        return api.tabs.getZoom(tab.id);
      }, origin);
    }
    expect(await applyNativeZoom()).toBe(2);
    const metrics = await page.evaluate(() => ({ layout: innerWidth, outer: outerWidth, visualScale: visualViewport?.scale, dpr: devicePixelRatio }));
    expect(metrics.outer).toBeGreaterThanOrEqual(1200);
    expect(metrics.layout).toBeGreaterThanOrEqual(metrics.outer / 2 - 32);
    expect(metrics.layout).toBeLessThanOrEqual(660);
    await assertPageFits(page);
    await expect(page.getByRole('heading', { name: '学习项目', exact: true })).toBeVisible();
    const assessment = await serverRPC<Assessment>(request, 'StartAssessment', longHash, 'pretest');
    await page.goto(`${baseURL}/?pack=${longHash}&view=learn&phase=pretest&q=${assessment.item_ids![0]}`);
    expect(await applyNativeZoom()).toBe(2);
    await expect(page.getByRole('textbox', { name: '你的 SQL 查询', exact: true })).toBeVisible();
    await assertPageFits(page);
    const submit = page.getByRole('button', { name: '提交本题', exact: true });
    await submit.scrollIntoViewIfNeeded(); await expect(submit).toBeInViewport();
    // Native tab zoom changes the compositor surface. A fullPage CSS clip can crop it.
    const viewportImage = await page.screenshot({ path: info.outputPath('native-browser-zoom-200-playwright-crop.png'), fullPage: false, scale: 'device' });
    const session = await context.newCDPSession(page);
    const capture = await session.send('Page.captureScreenshot', { format: 'png', fromSurface: true, captureBeyondViewport: false });
    const surfaceImage = Buffer.from(capture.data, 'base64');
    writeFileSync(info.outputPath('native-browser-zoom-200.png'), surfaceImage);
    await session.detach();
    const screenshotDimensions = { viewport: { width: viewportImage.readUInt32BE(16), height: viewportImage.readUInt32BE(20) }, surface: { width: surfaceImage.readUInt32BE(16), height: surfaceImage.readUInt32BE(20) } };
    await info.attach('native-zoom-metrics', { body: JSON.stringify({ nativeBrowserZoom: 2, ...metrics, screenshotDimensions }, null, 2), contentType: 'application/json' });
    writeFileSync(info.outputPath('native-zoom-metrics.json'), JSON.stringify({ nativeBrowserZoom: 2, ...metrics, screenshotDimensions }, null, 2));
  } finally { await context.close(); }
});
