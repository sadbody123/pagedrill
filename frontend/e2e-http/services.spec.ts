import { expect, test, type Page } from '@playwright/test';

async function serviceRPC(page: Page, name: string, ...args: unknown[]) {
  return page.evaluate(async ({ name, args }) => {
    const { token } = await (await fetch('/api/session')).json();
    const result = await fetch(`/api/rpc/${name}`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': token }, body: JSON.stringify({ args }) });
    if (!result.ok) throw new Error(await result.text());
    return result.json();
  }, { name, args });
}

test('real HTTP: creates and selects a library, uploads Markdown, and keeps mobile controls reachable', async ({ page }, info) => {
  const failures: string[] = [];
  page.on('pageerror', (error) => failures.push(error.message));
  await page.goto('/library');
  const name = `SQL 验收资料 ${Date.now()}`;
  await page.getByLabel('新资料库名称').fill(name);
  await page.getByRole('button', { name: '创建资料库', exact: true }).click();
  await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
  await expect(page).toHaveURL(/library=/);
  const chooserPromise = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: '导入文件', exact: true }).click();
  await (await chooserPromise).setFiles({ name: 'sql-ui-acceptance.md', mimeType: 'text/markdown', buffer: Buffer.from('# 查询基础\n\nSELECT 用于查询记录。\n\n## 缺失值\n\nIS NULL 用来检查缺失值。', 'utf8') });
  await expect(page.getByText(/已创建导入任务/)).toBeVisible();
  await expect.poll(async () => {
    const state = await serviceRPC(page, 'Bootstrap');
    return state.libraries.find((entry: { name: string }) => entry.name === name)?.document_count ?? 0;
  }, { timeout: 30_000 }).toBe(1);
  await page.reload();
  const current = page.getByRole('region', { name: '当前资料库' });
  await expect(current.getByText(/1 份文档/)).toBeVisible();
  await expect(page.getByRole('checkbox', { name: /允许云端处理必要摘录/ })).not.toBeChecked();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole('button', { name: '导入文件夹', exact: true })).toBeVisible();
  await expect(page.getByRole('checkbox', { name: /允许云端处理必要摘录/ })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
  await page.screenshot({ path: info.outputPath('mobile-library-real-http.png'), fullPage: true });
  expect(failures).toEqual([]);
});

test('real HTTP: settings save persists, reading preference restores, and Web shows executable backup guidance', async ({ page, request }, info) => {
  await page.goto('/settings');
  const before = await serviceRPC(page, 'GetSettings');
  let originalFailure: unknown;
  try {
    const model = page.getByLabel('对话模型', { exact: true });
    await expect(model).toBeEnabled();
    await model.fill('ui-acceptance-model');
    await page.getByRole('button', { name: '保存设置', exact: true }).click();
    await expect(page.getByText('设置已保存。', { exact: true })).toBeVisible();
    await page.getByLabel('阅读字号', { exact: true }).selectOption('20');
    await page.reload();
    await expect(model).toHaveValue('ui-acceptance-model');
    await expect(page.getByLabel('阅读字号', { exact: true })).toHaveValue('20');
    await expect(page.getByRole('button', { name: '导出完整备份', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: '恢复完整备份', exact: true })).toHaveCount(0);
    await expect(page.getByLabel('Windows 备份和恢复命令')).toContainText('backup export --file backup.cgbak');
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
    await page.screenshot({ path: info.outputPath('mobile-settings-real-http.png'), fullPage: true });
  } catch (error) {
    originalFailure = error;
    throw error;
  } finally {
    // Cleanup uses an independent HTTP context, so a closed browser cannot mask
    // the failing UI action. This still restores settings in the real Go core.
    try {
      const session = await request.get('/api/session', { timeout: 5000 });
      const { token } = await session.json();
      const result = await request.post('/api/rpc/SaveSettings', { timeout: 5000, headers: { 'X-CSRF-Token': token }, data: { args: [before] } });
      expect(result.ok()).toBe(true);
    } catch (error) {
      if (!originalFailure) throw error;
      await info.attach('settings-cleanup-error', { body: String(error), contentType: 'text/plain' });
    }
  }
});
