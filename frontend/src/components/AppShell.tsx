import { BookOpen, ChartNoAxesCombined, CircleHelp, Compass, Database, HardDrive, History, LoaderCircle, Map, MoreHorizontal, RefreshCw, Settings2, X } from 'lucide-react';
import { useEffect, useRef, useState, type MouseEvent } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { desktop, onJobEvent } from '../api/wails';
import { jobStatusFromEvent, type JobEventName, useAppStore } from '../store/appStore';

const webLinks = [['/', BookOpen, '学习项目', '项目'], ['/library', Database, '资料库', '资料'], ['/records', ChartNoAxesCombined, '学习记录', '记录']] as const;
const nativeLinks = [['/', Compass, '资料生成', '探索'], ['/library', Database, '资料库', '资料'], ['/history', History, '旧版学习记录', '记录']] as const;
const jobLabels: Record<string, string> = { import: '处理资料', import_sources: '处理资料', ingest: '处理资料', discovery: '生成学习目标', discover: '生成学习目标', diagnostic: '准备前测', course: '生成课程', practice: '准备练习', catalog: '同步开放资料' };

export function AppShell() {
  const { bootstrap, loading, error, refresh, upsertJob } = useAppStore();
  const jobs = useAppStore((state) => state.jobs);
  const activeJob = jobs.find((job) => job.status === 'queued' || job.status === 'running');
  const location = useLocation();
  const isNative = Boolean(window.go?.main?.App);
  const links = isNative ? nativeLinks : webLinks;
  const params = new URLSearchParams(location.search);
  const focused = location.pathname.startsWith('/course/') || Boolean(params.get('pack') && ['learn', 'read'].includes(params.get('view') || ''));
  const [cancelling, setCancelling] = useState(false);
  const [jobNotice, setJobNotice] = useState('');
  const [jobError, setJobError] = useState('');
  const [moreOpen, setMoreOpen] = useState(false);
  const moreDialog = useRef<HTMLDialogElement>(null);
  const moreTrigger = useRef<HTMLButtonElement>(null);
  const helpDialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    void refresh();
    const names: JobEventName[] = ['job.progress', 'job.completed', 'job.failed', 'job.cancelled'];
    const cleanups = names.map((name) => onJobEvent(name, (event) => {
      upsertJob({ id: event.id, stage: event.stage, progress: event.progress, status: jobStatusFromEvent(name, event.status) });
      if (name !== 'job.progress') void refresh();
    }));
    return () => cleanups.forEach((cleanup) => cleanup());
  }, [refresh, upsertJob]);

  useEffect(() => {
    if (moreDialog.current?.open) moreDialog.current.close();
    if (helpDialog.current?.open) helpDialog.current.close();
    setMoreOpen(false);
  }, [location.pathname, location.search]);

  async function cancelActiveJob() {
    if (!activeJob || cancelling) return;
    setCancelling(true); setJobError(''); setJobNotice('');
    try {
      await desktop().CancelJob(activeJob.id);
      await refresh();
      setJobNotice('已请求取消任务，可在资料或旧版记录中查看处理结果。');
    } catch (reason) {
      setJobError(`未能取消任务：${reason instanceof Error ? reason.message : String(reason)}。可以再次取消，当前页面已保留。`);
    } finally { setCancelling(false); }
  }

  function openHelp(event: MouseEvent<HTMLButtonElement>) {
    const launcher = moreDialog.current?.open ? moreTrigger.current : event.currentTarget;
    moreDialog.current?.close(); setMoreOpen(false);
    launcher?.focus({ preventScroll: true });
    helpDialog.current?.showModal();
  }

  const moreActive = ['/settings', '/map', '/explore', '/history'].includes(location.pathname) && !links.some(([to]) => to === location.pathname);
  return <div className={`shell${focused ? ' shell-focused' : ''}${activeJob ? ' has-active-job' : ''}`}>
    <a className="skip-link" href="#main-content">跳到主要内容</a>
    {!focused && <>
      <aside className="sidebar" aria-label="应用导航">
        <NavLink to="/" className="brand" aria-label="PageDrill 首页">
          <img src="/pagedrill.svg" width="32" height="32" alt="" />
          <strong>PageDrill</strong>
        </NavLink>
        <nav className="primary-navigation" aria-label="主导航">{links.map(([to, Icon, label]) => <NavLink key={to} to={to} end={to === '/'} aria-label={label} title={label}><Icon size={19} aria-hidden="true" /><span>{label}</span></NavLink>)}</nav>
        <div className="sidebar-footer">
          <button type="button" onClick={openHelp}><CircleHelp size={19} aria-hidden="true" /><span>帮助与反馈</span></button>
          <NavLink to="/settings"><Settings2 size={19} aria-hidden="true" /><span>设置</span></NavLink>
          <div className="storage-note"><HardDrive size={16} aria-hidden="true" /><span>数据保存在本机</span></div>
          <small className="version">{bootstrap?.version || '本地学习空间'}</small>
        </div>
      </aside>
      <nav className="mobile-navigation" aria-label="移动主导航">
        {links.map(([to, Icon, label, shortLabel]) => <NavLink key={to} to={to} end={to === '/'} aria-label={label}><Icon size={21} aria-hidden="true" /><span>{shortLabel}</span></NavLink>)}
        <button ref={moreTrigger} type="button" className={moreActive || moreOpen ? 'active' : ''} aria-expanded={moreOpen} aria-haspopup="dialog" aria-controls="more-navigation" onClick={event => { event.currentTarget.focus({ preventScroll: true }); moreDialog.current?.showModal(); setMoreOpen(true); }}><MoreHorizontal size={21} aria-hidden="true" /><span>更多</span></button>
      </nav>
    </>}
    <main id="main-content" className="main" tabIndex={-1}>
      {error && <section className="service-connection-error" role="alert"><div><strong>暂时无法连接本地服务</strong><p>{error}</p><small>请确认本地服务仍在运行，再重试连接。当前页面和输入会保留。</small></div><button type="button" disabled={loading} onClick={() => { void refresh(); }}><RefreshCw size={16} aria-hidden="true" />{loading ? '正在连接…' : '重试连接'}</button></section>}
      {activeJob && <section className="global-taskbar" aria-label="后台任务"><LoaderCircle size={18} className="spin" aria-hidden="true" /><div><strong>{jobLabels[activeJob.kind] || '后台任务'}</strong><small>{activeJob.status === 'queued' ? '等待开始' : '正在处理，完成后会更新页面'}{activeJob.progress > 0 ? ` · ${Math.round(activeJob.progress)}%` : ''}</small></div><progress max={100} value={activeJob.progress} aria-label="任务进度" /><button type="button" disabled={cancelling} onClick={() => { void cancelActiveJob(); }}><X size={16} aria-hidden="true" />{cancelling ? '正在取消…' : '取消任务'}</button></section>}
      {jobError && <p className="shell-notice shell-notice-error" role="alert">{jobError}</p>}
      {jobNotice && <p className="shell-notice" role="status">{jobNotice}</p>}
      <Outlet />
    </main>
    <dialog id="more-navigation" className="shell-dialog more-dialog" ref={moreDialog} aria-labelledby="more-heading" onClose={() => setMoreOpen(false)} onClick={(event) => { if (event.target === event.currentTarget) event.currentTarget.close(); }}>
      <header><h2 id="more-heading">更多</h2><button type="button" aria-label="关闭更多导航" onClick={() => moreDialog.current?.close()}><X size={20} aria-hidden="true" /></button></header>
      <nav aria-label="更多导航"><NavLink to="/settings"><Settings2 size={20} aria-hidden="true" />设置</NavLink>{isNative ? <NavLink to="/map"><Map size={20} aria-hidden="true" />旧版学习地图</NavLink> : <><NavLink to="/explore"><Compass size={20} aria-hidden="true" />使用自己的资料</NavLink><NavLink to="/history"><History size={20} aria-hidden="true" />旧版课程与探索记录</NavLink></>}<button type="button" onClick={openHelp}><CircleHelp size={20} aria-hidden="true" />帮助与反馈</button></nav>
    </dialog>
    <dialog className="shell-dialog help-dialog" ref={helpDialog} aria-labelledby="help-heading" onClick={(event) => { if (event.target === event.currentTarget) event.currentTarget.close(); }}>
      <header><h2 id="help-heading">从这里开始</h2><button type="button" aria-label="关闭帮助" onClick={() => helpDialog.current?.close()}><X size={20} aria-hidden="true" /></button></header>
      <ol>
        {!isNative && <li><strong>先体验一个学习项目</strong><p>SQL 项目无需账号或模型密钥。进入项目后先尝试前测，再按阶段继续。</p></li>}
        <li><strong>使用自己的资料</strong><p>在资料库导入文档，再设置学习目标。生成内容会标为待验证草稿；云处理需要你明确授权。</p></li>
        {isNative ? <li><strong>查看旧版学习记录</strong><p>课程、探索历史和学习地图继续保留。这些记录与学习包的独立验证分别呈现。</p></li> : <li><strong>阅读和通过分别记录</strong><p>使用提示或试运行会记录为辅助。正式答案提交后保留原记录，不能覆盖。</p></li>}
        <li><strong>带走你的成果</strong><p>{isNative ? '课程页保留 PPTX 导出。设置中可以查看本地备份与恢复方式。' : '学习包分享内容，个人记录保存作答；两种导出分别提供。'}</p></li>
      </ol>
      <a className="shell-feedback-link" href="https://github.com/sadbody123/pagedrill/issues" target="_blank" rel="noreferrer">报告问题或提出建议 ↗</a>
    </dialog>
  </div>;
}
