import { ArchiveRestore, CheckCircle2, CircleAlert, Download, ExternalLink, LoaderCircle, Power, RefreshCw, Save, Scale, ScanText, Server, Shield, Trash2, Type, Upload } from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useRef, useState } from 'react';
import { desktop } from '../api/wails';
import type { Settings, UpdateInfo } from '../api/types';
import { useReadingPreferences } from '../hooks/useReadingPreferences';
import { useAppStore } from '../store/appStore';
import '../styles/services-ui.css';

const empty: Settings = { language: 'zh', model_provider: '', chat_model: '', embedding_model: '', base_url: '', ollama_url: 'http://127.0.0.1:11434', ocr_executable: '', catalog_url: '', catalog_public_key: '' };

export function SettingsPage() {
  const native = !!window.go?.main?.App;
  const reading = useReadingPreferences();
  const [settings, setSettings] = useState(empty);
  const [baseline, setBaseline] = useState('');
  const [apiKey, setAPIKey] = useState('');
  const [hasKey, setHasKey] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState('');
  const busyRef = useRef(false);
  const advancedRef = useRef<HTMLDetailsElement>(null);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [feedbackScope, setFeedbackScope] = useState('load');
  const [deleteKeyConfirm, setDeleteKeyConfirm] = useState(false);
  const [restoreConfirm, setRestoreConfirm] = useState(false);
  const [restartRequired, setRestartRequired] = useState(false);
  const [update, setUpdate] = useState<UpdateInfo | null>(null);
  const changed = loaded && (JSON.stringify(settings) !== baseline || (settings.model_provider === 'openai-compatible' && !!apiKey));

  const load = useCallback(async () => {
    setLoading(true); setError(''); setFeedbackScope('load');
    try {
      const [next, keyExists] = await Promise.all([desktop().GetSettings(), desktop().HasAPIKey()]);
      setSettings(next); setBaseline(JSON.stringify(next)); setHasKey(keyExists); setLoaded(true);
    } catch (reason) { setError(`设置读取失败：${reason instanceof Error ? reason.message : '请重试连接。'}`); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    if (!loading && window.location.hash === '#advanced-sources' && advancedRef.current) {
      advancedRef.current.open = true;
      advancedRef.current.querySelector('summary')?.focus();
    }
  }, [loading]);
  useEffect(() => {
    if (!changed) return;
    const guard = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
    window.addEventListener('beforeunload', guard);
    return () => window.removeEventListener('beforeunload', guard);
  }, [changed]);

  async function run(operation: string, action: () => Promise<void>) {
    if (busyRef.current) return;
    busyRef.current = true; setBusy(operation); setError(''); setNotice('');
    setFeedbackScope(operation.startsWith('backup') || operation === 'quit' ? 'data' : operation === 'save' || operation === 'key' ? 'model' : 'about');
    try { await action(); }
    catch (reason) { setError(reason instanceof Error ? reason.message : '操作未完成，请重试。'); }
    finally { busyRef.current = false; setBusy(''); }
  }
  function field<K extends keyof Settings>(key: K, value: Settings[K]) { setSettings((current) => ({ ...current, [key]: value })); setNotice(''); }
  async function submit(event: FormEvent) {
    event.preventDefault(); if (!loaded || loading) return;
    await run('save', async () => {
      await desktop().SaveSettings(settings); setBaseline(JSON.stringify(settings));
      if (settings.model_provider === 'openai-compatible' && apiKey) {
        try { await desktop().SaveAPIKey(apiKey); }
        catch (reason) { throw new Error(`连接配置已保存，密钥保存失败：${reason instanceof Error ? reason.message : '请重试。'} 密钥输入仍保留在本页。`); }
        setHasKey(true); setAPIKey('');
      }
      await useAppStore.getState().refresh();
      setNotice('设置已保存。');
    });
  }
  async function removeAPIKey() {
    await run('key', async () => { await desktop().SaveAPIKey(''); setAPIKey(''); setHasKey(false); setDeleteKeyConfirm(false); await useAppStore.getState().refresh(); setNotice('已删除保存的密钥。预制 SQL 项目仍可学习。'); });
  }
  async function exportBackup() { await run('backup-export', async () => { const path = await desktop().ExportBackup(); if (path) setNotice('备份已导出。'); }); }
  async function importBackup() {
    await run('backup-import', async () => {
      const result = await desktop().ImportBackup(); setRestoreConfirm(false);
      if (result.restart_required) { setRestartRequired(true); setNotice('备份已完整验证，将在重新打开应用后生效。'); }
      else if (result.pending_path) setNotice('备份已验证，请按恢复结果重新打开应用。');
    });
  }
  async function checkForUpdates() {
    await run('update', async () => {
      setUpdate(null);
      const next = await desktop().CheckForUpdates();
      setUpdate(next);
      if (!next.latest_version) setNotice('GitHub 暂未找到 PageDrill 的正式发布版本。');
      else setNotice(next.available ? '发现新版本，可查看发布说明。' : '当前已是最新版本。');
    });
  }

  function feedback(scope: string) {
    if (scope !== feedbackScope) return null;
    return <>{error && <div className="svc-notice svc-notice-error" role="alert"><CircleAlert size={18}/><div><strong>操作未完成</strong><p>{error}</p></div>{!loaded && <button type="button" disabled={loading} onClick={() => void load()}>重试读取</button>}</div>}{notice && <p className="svc-notice svc-notice-success" role="status"><CheckCircle2 size={18}/>{notice}</p>}</>;
  }

  return <div className="page svc-page svc-settings-page">
    <header className="page-header compact"><div><h1>设置</h1><p>调整阅读体验、模型连接和本机数据管理。</p></div><span className="svc-environment">{native ? '桌面应用' : '本地 Web'}</span></header>
    {loading && <p className="svc-pending" role="status"><LoaderCircle size={17} className="spin"/>正在读取设置…</p>}
    {feedback('load')}
    <section className="svc-settings-section" aria-labelledby="reading-settings-title">
      <header><Type size={21}/><div><h2 id="reading-settings-title">阅读与显示</h2><p>立即应用并保存在本机，也可以在学习页中调整。</p></div></header>
      <div className="svc-settings-grid"><label htmlFor="reading-font-size">阅读字号<select id="reading-font-size" aria-label="阅读字号" value={reading.fontSize} onChange={(event) => reading.setFontSize(Number(event.target.value))}>{[...new Set([14, 16, 18, 20, 22, 24, 26, reading.fontSize])].sort((a, b) => a - b).map((size) => <option key={size} value={size}>{size} px</option>)}</select></label><label htmlFor="reading-line-height">阅读行距<select id="reading-line-height" aria-label="阅读行距" value={reading.lineHeight} onChange={(event) => reading.setLineHeight(Number(event.target.value))}>{[...new Set([1.6, 1.85, 2, reading.lineHeight])].sort((a, b) => a - b).map((height) => <option key={height} value={height}>{height} 倍</option>)}</select></label></div>
      <p className="svc-reading-sample" style={{ fontSize: reading.fontSize, lineHeight: reading.lineHeight }}>理解概念，再通过独立任务检查自己学会了什么。</p>
    </section>
    <form onSubmit={(event) => void submit(event)} className="svc-settings-form"><fieldset disabled={!loaded || loading || !!busy}>
      <section className="svc-settings-section" aria-labelledby="model-settings-title">
        <header><Server size={21}/><div><h2 id="model-settings-title">模型与连接</h2><p>资料生成需要模型。预制 SQL 项目的学习与评分无需配置。</p></div></header>
        <div className="svc-settings-grid">
          <label htmlFor="model-provider">提供方<select id="model-provider" aria-label="提供方" name="model_provider" value={settings.model_provider} onChange={(event) => field('model_provider', event.target.value)}><option value="">未配置</option><option value="ollama">本机 Ollama</option><option value="openai-compatible">OpenAI-compatible 云模型</option></select></label>
          <label htmlFor="chat-model">对话模型<input id="chat-model" name="chat_model" autoComplete="off" value={settings.chat_model} onChange={(event) => field('chat_model', event.target.value)} placeholder="例如：qwen3…"/></label>
          <label htmlFor="embedding-model">检索模型（Embedding）<input id="embedding-model" name="embedding_model" autoComplete="off" value={settings.embedding_model} onChange={(event) => field('embedding_model', event.target.value)} placeholder="例如：nomic-embed-text…"/></label>
          <label htmlFor="model-url">服务地址<input id="model-url" name="model_url" type="url" autoComplete="off" spellCheck={false} value={settings.model_provider === 'ollama' ? settings.ollama_url : settings.base_url} onChange={(event) => field(settings.model_provider === 'ollama' ? 'ollama_url' : 'base_url', event.target.value)} placeholder={settings.model_provider === 'ollama' ? 'http://127.0.0.1:11434' : 'https://api.example.com/v1'}/></label>
          {settings.model_provider === 'openai-compatible' && <div className="svc-key-field"><label htmlFor="model-api-key">API Key {hasKey ? '· 已保存' : ''}<input id="model-api-key" name="model_api_key" type="password" autoComplete="new-password" spellCheck={false} value={apiKey} onChange={(event) => { setAPIKey(event.target.value); setNotice(''); }} placeholder={hasKey ? '留空以保留现有密钥' : '输入密钥后保存'}/></label><p>密钥由系统凭据库保管，本页不读取已保存的密钥。</p>{hasKey && !deleteKeyConfirm && <button type="button" className="svc-danger-action" onClick={() => setDeleteKeyConfirm(true)}><Trash2 size={15}/>删除已保存密钥</button>}{deleteKeyConfirm && <div className="svc-inline-confirm"><p>删除后，使用云模型生成资料前需要重新配置密钥。</p><button type="button" className="svc-danger-action" onClick={() => void removeAPIKey()}>确认删除密钥</button><button type="button" onClick={() => setDeleteKeyConfirm(false)}>取消</button></div>}</div>}
        </div>
        <details className="svc-advanced"><summary>生成选项（可选）</summary><div className="svc-advanced-content">
          <div className="svc-settings-grid">
            {settings.model_provider === 'openai-compatible' && <label htmlFor="reasoning-effort">思考强度<select id="reasoning-effort" value={settings.reasoning_effort ?? ''} onChange={event => field('reasoning_effort', event.target.value)} aria-describedby="reasoning-effort-help"><option value="">由模型服务决定</option><option value="low">低</option><option value="medium">中</option><option value="high">高</option><option value="max">最高</option></select></label>}
            <label htmlFor="generation-timeout">生成等待上限<select id="generation-timeout" value={settings.generation_timeout_seconds ?? 0} onChange={event => field('generation_timeout_seconds', Number(event.target.value))} aria-describedby="generation-timeout-help"><option value={0}>默认 · 180 秒</option>{[...new Set([30, 60, 120, 180, 300, 600, ...(settings.generation_timeout_seconds ? [settings.generation_timeout_seconds] : [])])].sort((a, b) => a - b).map(seconds => <option key={seconds} value={seconds}>{seconds} 秒</option>)}</select></label>
          </div>
          {settings.model_provider === 'openai-compatible' && <p id="reasoning-effort-help">仅在服务支持时选择思考强度。较低强度通常等待更短；保留“由模型服务决定”时不会发送此选项。不支持的设置会显示实际错误。</p>}
          <p id="generation-timeout-help">每一步生成及其重试共用此上限，可设为 30–600 秒。你仍可在资料库取消任务。</p>
        </div></details>
      </section>
      <details ref={advancedRef} className="svc-settings-section svc-advanced" id="advanced-sources"><summary>高级资料选项：OCR 与开放目录</summary><div className="svc-advanced-content">
        <div><h3><ScanText size={18}/>本机 OCR</h3><p>扫描页无法提取文本时调用；未配置的页面会保留待处理状态。</p><label htmlFor="ocr-executable">OCR 可执行文件<input id="ocr-executable" name="ocr_executable" autoComplete="off" value={settings.ocr_executable} onChange={(event) => field('ocr_executable', event.target.value)} placeholder="可选，本机程序路径…"/></label></div>
        <div><h3><Shield size={18}/>开放目录</h3><p>填写发布方的签名清单地址与公钥，再到资料库同步。</p><div className="svc-settings-grid"><label htmlFor="catalog-url">目录清单地址<input id="catalog-url" type="url" name="catalog_url" autoComplete="off" spellCheck={false} value={settings.catalog_url} onChange={(event) => field('catalog_url', event.target.value)} placeholder="https://example.org/catalog.json"/></label><label htmlFor="catalog-key">Ed25519 公钥（Base64）<input id="catalog-key" name="catalog_public_key" autoComplete="off" spellCheck={false} value={settings.catalog_public_key} onChange={(event) => field('catalog_public_key', event.target.value)} placeholder="发布方提供的公钥…"/></label></div></div>
      </div></details>
      <div className="svc-save-bar"><button type="submit" className="primary"><Save size={17}/>{busy === 'save' ? '正在保存…' : '保存设置'}</button><span role="status">{changed ? '连接配置尚未保存' : loaded ? '连接配置已与本机同步' : '等待连接本地服务'}</span></div>
    </fieldset></form>
    {feedback('model')}
    <section className="svc-settings-section" aria-labelledby="backup-settings-title"><header><ArchiveRestore size={21}/><div><h2 id="backup-settings-title">数据与导出</h2><p>学习包和个人记录可在项目及学习记录页分别导出。完整备份还包括原始资料与本机数据库。</p></div></header>
      {native ? <><div className="svc-settings-actions"><button type="button" disabled={!!busy} onClick={() => void exportBackup()}><Download size={17}/>{busy === 'backup-export' ? '正在导出…' : '导出完整备份'}</button><button type="button" disabled={!!busy} onClick={() => setRestoreConfirm(true)}><Upload size={17}/>恢复完整备份</button></div>{restoreConfirm && <div className="svc-inline-confirm"><p>恢复会在验证后替换本机资料与记录，并需重新打开应用。请先保存当前数据。</p><button type="button" disabled={!!busy} onClick={() => void importBackup()}>选择并验证备份</button><button type="button" disabled={!!busy} onClick={() => setRestoreConfirm(false)}>取消恢复</button></div>}{restartRequired && <button type="button" className="primary" disabled={!!busy} onClick={() => void run('quit', async () => { await desktop().Quit(); })}><Power size={17}/>退出并重新打开应用</button>}</> : <div className="svc-backup-guide"><h3>在启动服务的本机终端备份与恢复</h3><p>Web 入口暂不提供完整备份的文件对话框。先停止服务，保持相同的数据目录，在程序所在目录运行下列命令；完成后重新启动服务。</p><p>Windows：</p><pre role="region" tabIndex={0} aria-label="Windows 备份和恢复命令"><code>{'.\\server.exe backup export --file backup.cgbak\n.\\server.exe backup import --file backup.cgbak'}</code></pre><details><summary>macOS / Linux 命令</summary><pre role="region" tabIndex={0} aria-label="macOS 和 Linux 备份和恢复命令"><code>{'./server backup export --file backup.cgbak\n./server backup import --file backup.cgbak'}</code></pre></details><p>恢复会替换本机数据，请先导出当前备份。若使用 <code>COURSE_GENERATOR_DATA_DIR</code> 指定了目录，备份和恢复命令也需使用同一配置。</p></div>}
    </section>
    {feedback('data')}
    <section className="svc-settings-section" aria-labelledby="about-settings-title">
      <header><Scale size={21}/><div><h2 id="about-settings-title">关于</h2><p>PageDrill · 代码按 AGPL-3.0-only 发布。</p></div></header>
      <div className="svc-settings-actions">
        <button type="button" disabled={!!busy} onClick={() => void checkForUpdates()}><RefreshCw size={17}/>{busy === 'update' ? '正在检查…' : '检查更新'}</button>
        <button type="button" disabled={!!busy} onClick={() => void run('source', () => desktop().OpenSourcePage())}><ExternalLink size={17}/>源代码与许可证</button>
        {update?.available && <button type="button" disabled={!!busy} onClick={() => void run('release', () => desktop().OpenReleasePage())}><ExternalLink size={17}/>查看新版本</button>}
      </div>
      {feedback('about')}
      {update && <p className="svc-muted">当前版本 {update.current_version}{update.latest_version && <> · 最新版本 {update.latest_version}。更新需要手动操作。</>}</p>}
      <p className="svc-muted">Copyright (C) 2026 sadbody123。可依许可证复制、修改和分发，不提供任何担保。</p>
    </section>
  </div>;
}
