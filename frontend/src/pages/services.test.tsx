// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import type { BootstrapState, Library, Settings } from '../api/types';
import { useAppStore } from '../store/appStore';
import { LibraryPage } from './LibraryPage';
import { SettingsPage } from './SettingsPage';

const { bridge } = vi.hoisted(() => ({ bridge: {} as Record<string, ReturnType<typeof vi.fn>> }));
vi.mock('../api/wails', () => ({ desktop: () => bridge, onSourceDrop: () => () => {} }));

const settings: Settings = { language: 'zh', model_provider: 'openai-compatible', chat_model: 'example-model', embedding_model: '', base_url: 'https://example.test/v1', ollama_url: '', ocr_executable: '', catalog_url: '', catalog_public_key: '' };
const library: Library = { id: 'old', name: '原有资料', description: '', origin: 'local', language: 'zh', cloud_processing_allowed: false, document_count: 0, unit_count: 0, status: 'ready', created_at: '' };
const bootstrap: BootstrapState = { app_name: 'test', version: 'test', data_directory: '', model_ready: false, model_label: '', libraries: [library], active_jobs: [], recent_jobs: [], migration: { status: 'not_checked' }, learning_map: { concepts: [], mastered_ratio: 0, mode: '', skipped_pages: 0, estimated_minutes: 0 } };
const originalRefresh = useAppStore.getState().refresh;

beforeEach(() => {
  delete window.go;
  localStorage.clear();
  for (const key of Object.keys(bridge)) delete bridge[key];
  bridge.GetSettings = vi.fn().mockResolvedValue(settings);
  bridge.HasAPIKey = vi.fn().mockResolvedValue(false);
  bridge.SaveSettings = vi.fn().mockResolvedValue(undefined);
  bridge.SaveAPIKey = vi.fn().mockResolvedValue(undefined);
  useAppStore.setState({ bootstrap, jobs: [], loading: false, error: '', refresh: vi.fn().mockResolvedValue(undefined) });
});
afterEach(() => { cleanup(); useAppStore.setState({ refresh: originalRefresh }); });

describe('settings recovery and environment capabilities', () => {
  it('distinguishes a missing stable release from an available update or a failed check', async () => {
    const info = { current_version: '1.0.0-beta.1', latest_version: '', available: false, release_url: '', published_at: '' };
    bridge.CheckForUpdates = vi.fn()
      .mockResolvedValueOnce(info)
      .mockResolvedValueOnce({ ...info, latest_version: '1.0.0', available: true })
      .mockRejectedValueOnce(new Error('无法检查新版本'));
    render(<SettingsPage/>);
    await screen.findByText('连接配置已与本机同步');
    const check = screen.getByRole('button', { name: '检查更新' });
    fireEvent.click(check);
    await screen.findByText('GitHub 暂未找到 PageDrill 的正式发布版本。');
    expect(screen.queryByText('当前已是最新版本。')).toBeNull();
    expect(screen.getByText('当前版本 1.0.0-beta.1')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '查看新版本' })).toBeNull();
    fireEvent.click(check);
    await screen.findByRole('button', { name: '查看新版本' });
    fireEvent.click(check);
    expect((await screen.findByRole('alert')).textContent).toContain('无法检查新版本');
    expect(screen.queryByRole('button', { name: '查看新版本' })).toBeNull();
  });

  it('restores and saves optional model generation controls as the shared contract types', async () => {
    bridge.GetSettings.mockResolvedValue({ ...settings, reasoning_effort: 'low', generation_timeout_seconds: 300 });
    render(<SettingsPage/>);
    const model = screen.getByLabelText('对话模型');
    await waitFor(() => expect(model.matches(':disabled')).toBe(false));
    fireEvent.click(screen.getByText('生成选项（可选）'));
    const effort = screen.getByLabelText('思考强度') as HTMLSelectElement;
    const timeout = screen.getByLabelText('生成等待上限') as HTMLSelectElement;
    expect(effort.value).toBe('low');
    expect(timeout.value).toBe('300');
    fireEvent.change(effort, { target: { value: '' } });
    fireEvent.change(timeout, { target: { value: '180' } });
    fireEvent.click(screen.getByRole('button', { name: '保存设置' }));
    await screen.findByText('设置已保存。');
    expect(bridge.SaveSettings).toHaveBeenCalledWith(expect.objectContaining({ reasoning_effort: '', generation_timeout_seconds: 180 }));
    expect(bridge.SaveAPIKey).not.toHaveBeenCalled();
  });
  it('shows real CLI instructions instead of unavailable Web backup actions', async () => {
    render(<SettingsPage/>);
    await waitFor(() => expect(screen.getByLabelText('对话模型').matches(':disabled')).toBe(false));
    expect(screen.queryByRole('button', { name: '导出完整备份' })).toBeNull();
    expect(screen.queryByRole('button', { name: '恢复完整备份' })).toBeNull();
    expect(screen.getByLabelText('Windows 备份和恢复命令').textContent).toContain('server.exe backup export --file backup.cgbak');
    expect((screen.getByLabelText('阅读行距') as HTMLSelectElement).value).toBe('1.85');
  });

  it('keeps model and key input after a failed save and retries without losing either', async () => {
    bridge.SaveSettings.mockRejectedValueOnce(new Error('服务暂时不可用'));
    render(<SettingsPage/>);
    const model = screen.getByLabelText('对话模型') as HTMLInputElement;
    await waitFor(() => expect(model.matches(':disabled')).toBe(false));
    fireEvent.change(model, { target: { value: 'my-model' } });
    const key = screen.getByLabelText('API Key') as HTMLInputElement;
    fireEvent.change(key, { target: { value: 'fake-test-key' } });
    fireEvent.click(screen.getByRole('button', { name: '保存设置' }));
    await screen.findByRole('alert');
    expect(model.value).toBe('my-model'); expect(key.value).toBe('fake-test-key');
    expect(bridge.SaveAPIKey).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '保存设置' }));
    await screen.findByText('设置已保存。');
    expect(bridge.SaveAPIKey).toHaveBeenCalledWith('fake-test-key');
    expect(key.value).toBe('');
  });

  it('reports a partial save accurately when credential storage fails', async () => {
    bridge.SaveAPIKey.mockRejectedValueOnce(new Error('凭据库不可用'));
    render(<SettingsPage/>);
    const key = await screen.findByLabelText('API Key') as HTMLInputElement;
    await waitFor(() => expect(key.matches(':disabled')).toBe(false));
    fireEvent.change(key, { target: { value: 'fake-test-key' } });
    fireEvent.click(screen.getByRole('button', { name: '保存设置' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('连接配置已保存，密钥保存失败'));
    expect(key.value).toBe('fake-test-key');
    expect(screen.queryByText('设置已保存。')).toBeNull();
  });
});

describe('library creation recovery', () => {
  it('retains the name on failure, retries, then selects the actual newly created library', async () => {
    const created: Library = { ...library, id: 'new', name: 'SQL 笔记' };
    bridge.CreateLibrary = vi.fn().mockRejectedValueOnce(new Error('创建失败')).mockResolvedValue(created);
    useAppStore.setState({ refresh: vi.fn(async () => { useAppStore.setState({ bootstrap: { ...bootstrap, libraries: [library, created] } }); }) });
    render(<MemoryRouter><LibraryPage/></MemoryRouter>);
    const name = screen.getByLabelText('新资料库名称') as HTMLInputElement;
    fireEvent.change(name, { target: { value: 'SQL 笔记' } });
    fireEvent.click(screen.getByRole('button', { name: '创建资料库' }));
    await screen.findByRole('alert');
    expect(name.value).toBe('SQL 笔记');
    fireEvent.click(screen.getByRole('button', { name: '重试此操作' }));
    await screen.findByRole('heading', { name: 'SQL 笔记' });
    const selected = screen.getByRole('button', { name: /SQL 笔记.*份文档/ });
    expect(selected.getAttribute('aria-pressed')).toBe('true');
    expect(bridge.CreateLibrary).toHaveBeenCalledTimes(2);
    expect(name.value).toBe('');
  });
});
