import { BookOpen, CheckCircle2, CircleAlert, FileText, FileUp, FolderOpen, FolderPlus, LoaderCircle, RefreshCw, RotateCcw, ShieldCheck, X } from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { desktop, onSourceDrop } from '../api/wails';
import { useAppStore } from '../store/appStore';
import '../styles/services-ui.css';

const jobLabels: Record<string, string> = { import: '导入资料', import_sources: '导入资料', catalog_sync: '同步开放目录', sync_catalog: '同步开放目录', start_discovery: '生成学习方向', start_diagnostic: '生成前测', generate_course: '生成课程草稿', start_practice: '生成练习' };
const jobStatuses: Record<string, string> = { queued: '排队中', running: '处理中', blocked: '需要处理', failed: '失败', completed: '已完成', cancelled: '已取消' };

export function LibraryPage() {
  const native = !!window.go?.main?.App;
  const { bootstrap, jobs, refresh, loading } = useAppStore();
  const libraries = bootstrap?.libraries ?? [];
  const [params, setParams] = useSearchParams();
  const selectedId = params.get('library') ?? '';
  const libraryId = libraries.some((library) => library.id === selectedId) ? selectedId : libraries[0]?.id ?? '';
  const selected = libraries.find((library) => library.id === libraryId);
  const [name, setName] = useState('');
  const [busy, setBusy] = useState('');
  const busyRef = useRef(false);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [retry, setRetry] = useState<null | (() => Promise<void>)>(null);
  const nameInput = useRef<HTMLInputElement>(null);

  const run = useCallback(async (operation: string, action: () => Promise<void>): Promise<void> => {
    if (busyRef.current) return;
    busyRef.current = true; setBusy(operation); setError(''); setNotice(''); setRetry(null);
    try { await action(); }
    catch (reason) {
      setError(reason instanceof Error ? reason.message : '操作未完成，请重试。');
      setRetry(() => () => run(operation, action));
    } finally { busyRef.current = false; setBusy(''); }
  }, []);

  async function create() {
    const title = name.trim();
    if (!title) { nameInput.current?.focus(); return; }
    await run('create', async () => {
      const library = await desktop().CreateLibrary({ name: title, description: '本地自主学习资料', language: 'zh', cloud_processing_allowed: false });
      setParams({ library: library.id }); setName('');
      setNotice(`已创建资料库“${library.name}”，可以导入第一份资料。`);
      await refresh();
    });
  }

  const importPaths = useCallback(async (paths: string[]) => {
    if (!paths.length) return;
    if (!libraryId) throw new Error('请先创建资料库，再导入资料。');
    const job = await desktop().ImportSources({ library_id: libraryId, paths });
    setNotice(`已创建导入任务 ${job.id.slice(0, 8)}。解析状态会显示在最近任务中。`);
    await refresh();
  }, [libraryId, refresh]);

  async function choose(folder = false) {
    if (!libraryId) { nameInput.current?.focus(); return; }
    await run(folder ? 'folder' : 'upload', async () => {
      if (folder) { const path = await desktop().ChooseSourceFolder(); if (path) await importPaths([path]); }
      else await importPaths(await desktop().ChooseSources());
    });
  }

  async function syncCatalog() {
    await run('catalog', async () => {
      const settings = await desktop().GetSettings();
      if (!settings.catalog_url || !settings.catalog_public_key) throw new Error('请先在设置的“高级资料选项”中填写开放目录地址和公钥。');
      const job = await desktop().SyncCatalog({ manifest_url: settings.catalog_url, public_key: settings.catalog_public_key });
      setNotice(`已创建目录同步任务 ${job.id.slice(0, 8)}。`); await refresh();
    });
  }

  async function setCloudProcessing(allowed: boolean) {
    await run('cloud', async () => {
      await desktop().SetLibraryCloudProcessing(libraryId, allowed); await refresh();
      setNotice(allowed ? '已允许云模型处理此资料库的必要检索摘录。' : '已关闭云端处理，后续请求不会发送此资料库摘录。');
    });
  }

  async function updateJob(id: string, action: 'retry' | 'cancel') {
    await run(`${action}:${id}`, async () => {
      if (action === 'retry') await desktop().RetryJob(id); else await desktop().CancelJob(id);
      await refresh(); setNotice(action === 'retry' ? '任务已重新排队。' : '已请求取消任务，请以任务状态为准。');
    });
  }

  useEffect(() => onSourceDrop((paths) => { void run('upload', () => importPaths(paths)); }), [importPaths, run]);

  return <div className="page svc-page svc-library-page">
    <header className="page-header compact"><div><h1>资料库</h1><p>保存自己的技术资料，查看处理状态，再带入学习。</p></div><div className="header-actions">
      <button type="button" disabled={!!busy || !libraryId} onClick={() => void choose(true)}><FolderOpen size={17}/>{busy === 'folder' ? '选择或上传中…' : '导入文件夹'}</button>
      <button type="button" className="primary" disabled={!!busy || !libraryId} onClick={() => void choose()}><FileUp size={17}/>{busy === 'upload' ? '选择或上传中…' : '导入文件'}</button>
    </div></header>
    {error && <div className="svc-notice svc-notice-error" role="alert"><CircleAlert size={18}/><div><strong>操作未完成</strong><p>{error}</p></div>{retry && <button type="button" disabled={!!busy} onClick={() => void retry()}>重试此操作</button>}</div>}
    {notice && <p className="svc-notice svc-notice-success" role="status"><CheckCircle2 size={18}/>{notice}</p>}
    {busy && <p className="svc-pending" role="status"><LoaderCircle size={16} className="spin"/>{busy === 'upload' || busy === 'folder' ? '选择文件后会上传到本地服务，请等待导入任务建立。' : busy === 'create' ? '正在创建资料库…' : busy === 'cloud' ? '正在保存云端处理授权…' : '正在处理请求…'}</p>}
    <div className="svc-library-layout">
      <aside className="svc-library-index" aria-label="资料库列表">
        <form className="svc-new-library" onSubmit={(event) => { event.preventDefault(); void create(); }}>
          <label htmlFor="new-library-name">新资料库名称</label><div><input ref={nameInput} id="new-library-name" name="library_name" autoComplete="off" value={name} onChange={(event) => setName(event.target.value)} placeholder="例如：数据库笔记…" disabled={busy === 'create'}/><button type="submit" aria-label="创建资料库" title="创建资料库" disabled={!!busy || !name.trim()}><FolderPlus size={19}/></button></div>
        </form>
        {loading && !bootstrap && <p role="status" className="svc-muted">正在读取资料库…</p>}
        {libraries.map((library) => <button type="button" key={library.id} className={`svc-library-choice ${libraryId === library.id ? 'is-selected' : ''}`} aria-pressed={libraryId === library.id} disabled={!!busy} onClick={() => { setParams({ library: library.id }); setError(''); setNotice(''); }}><BookOpen size={18}/><span><strong>{library.name}</strong><small>{library.document_count ?? 0} 份文档 · {library.unit_count ?? 0} 个内容单元</small></span></button>)}
        <details className="svc-library-tools"><summary>更多导入方式</summary><p>开放目录需要发布方的地址与签名公钥。</p><button type="button" disabled={!!busy} onClick={() => void syncCatalog()}><RefreshCw size={16}/>同步开放目录</button><Link to="/settings#advanced-sources">配置开放目录 →</Link></details>
      </aside>
      <section className="svc-library-content" aria-label="当前资料库">
        {!selected ? <div className="svc-empty"><FileText size={32}/><h2>建立第一份学习资料库</h2><p>先为资料库命名，再添加 PDF、PPTX、DOCX、Markdown 或 TXT 文件。</p><button type="button" className="primary" onClick={() => nameInput.current?.focus()}>填写资料库名称</button>{native ? <Link to="/explore">返回资料生成 →</Link> : <Link to="/">也可以先体验预制 SQL 学习项目 →</Link>}</div> : <>
          <div className="svc-library-heading"><div><span className="svc-overline">{selected.origin === 'catalog' ? '开放目录' : '本机资料'}</span><h2>{selected.name}</h2><p>{selected.document_count ?? 0} 份文档 · {selected.unit_count ?? 0} 个可检索内容单元</p></div><Link className="svc-action-link" to={`/explore?library=${encodeURIComponent(libraryId)}`}>使用这些资料学习 →</Link></div>
          <button type="button" className="svc-import-target" disabled={!!busy} onClick={() => void choose()}><FileUp size={27}/><strong>{selected.document_count ? '继续添加资料' : '导入第一份资料'}</strong><span>选择文件上传至本地服务。扫描页需要 OCR 时会明确标记。</span></button>
          <div className="svc-consent"><ShieldCheck size={21}/><label htmlFor="cloud-processing"><strong>允许云端处理必要摘录</strong><span>云模型只接收检索后的必要摘录，原始文件不会上传。此授权可随时关闭。</span></label><input id="cloud-processing" type="checkbox" checked={!!selected.cloud_processing_allowed} disabled={!!busy} onChange={(event) => void setCloudProcessing(event.target.checked)}/></div>
          <p className="svc-muted svc-library-privacy">资料保存在本机。导入资料与允许云端处理是两个独立操作。</p>
        </>}
        <section className="svc-jobs" aria-label="最近任务"><header><h2>最近任务</h2><span>所有资料与生成任务</span></header>
          {!jobs.length ? <p className="svc-muted">导入或生成开始后，处理状态会显示在这里。</p> : <ul>{jobs.map((job) => <li key={job.id} className={`svc-job svc-job-${job.status}`}>
            <span className="svc-job-icon">{job.status === 'failed' || job.status === 'blocked' ? <CircleAlert size={19}/> : job.status === 'completed' ? <CheckCircle2 size={19}/> : <RefreshCw className={job.status === 'running' ? 'spin' : ''} size={18}/>}</span>
            <div className="svc-job-description"><strong>{jobLabels[job.kind] ?? job.kind}</strong><span>{job.error ? `${job.error.message}${job.error.action ? ` · ${job.error.action}` : ''}` : job.stage}</span><small>{jobStatuses[job.status] ?? job.status}</small></div>
            <div className="svc-job-progress">{(job.status === 'queued' || job.status === 'running') && <progress aria-label={`${jobLabels[job.kind] ?? job.kind}进度`} max={100} value={Math.max(0, Math.min(100, job.progress ?? 0))}/>}</div>
            {(job.status === 'queued' || job.status === 'running') ? <button type="button" title="取消任务" aria-label="取消任务" disabled={!!busy} onClick={() => void updateJob(job.id, 'cancel')}><X size={17}/></button> : (job.status === 'blocked' || (job.status === 'failed' && job.error?.recoverable)) ? <button type="button" title="重试任务" aria-label="重试任务" disabled={!!busy} onClick={() => void updateJob(job.id, 'retry')}><RotateCcw size={17}/></button> : null}
          </li>)}</ul>}
        </section>
      </section>
    </div>
  </div>;
}
