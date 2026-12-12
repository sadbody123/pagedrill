import { ArrowLeft, ArrowRight, Check, ChevronDown, Download, Info, MoreHorizontal, Play, Upload } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { rpc } from '../../api/generated';
import { download } from '../../api/http';
import { useReadingPreferences } from '../../hooks/useReadingPreferences';
import { Dialog } from '../Dialog';
import { MarkdownContent } from '../MarkdownContent';
import { AssessmentTask } from './AssessmentTask';
import { PackReport } from './PackReport';
import { completed, dateLabel, independentCount, phaseAvailable, phaseName, phases, statusNames, suggestedPhase, type Assessment, type Pack, type Progress } from './packUI';

export function ProjectWorkspace({ hash, onImport, onProgress }: { hash: string; onImport: () => void; onProgress: () => void }) {
  const [params, setParams] = useSearchParams(); const phaseParam = params.get('phase'); const itemParam = params.get('q'); const view = params.get('view') ?? 'overview';
  const [pack, setPack] = useState<Pack | null>(null); const [progress, setProgress] = useState<Progress | null>(null); const [assessment, setAssessment] = useState<Assessment | null>(null);
  const [due, setDue] = useState(false); const [loading, setLoading] = useState(true); const [busy, setBusy] = useState(''); const [error, setError] = useState(''); const [success, setSuccess] = useState('');
  const [dialog, setDialog] = useState(''); const [readAuthorized, setReadAuthorized] = useState(false); const [retry, setRetry] = useState(0);
  const [errorRetry, setErrorRetry] = useState<(() => void) | null>(null);
  const lock = useRef(false); const reading = useReadingPreferences();
  const firstUnanswered = assessment?.item_ids?.find(id => !assessment.responses?.some(r => r.question_id === id));
  const itemId = itemParam && assessment?.item_ids?.includes(itemParam) ? itemParam : firstUnanswered;
  const question = pack?.questions?.find(q => q.id === itemId);
  const lesson = pack?.skills?.find(s => s.id === question?.skill_id) ?? pack?.skills?.[0];
  const focus = view === 'learn' || view === 'read';
  const canRead = readAuthorized || !assessment || assessment.phase === 'practice' || assessment.status === 'completed' || Boolean(assessment.responses?.some(r => r.question_id === question?.id));
  useEffect(() => {
    let live = true; setLoading(true); setError(''); setErrorRetry(null);
    void Promise.all([rpc('GetPackage', hash), rpc('PackageProgress', hash), rpc('DueReviews')]).then(([content, state, reviews]) => {
      if (!live) return; setPack(content); setProgress(state); setDue(Boolean(reviews?.some(a => a.hash === hash))); setAssessment(state.assessments?.find(a => a.phase === phaseParam) ?? state.assessments?.find(a => a.status === 'active') ?? state.assessments?.at(-1) ?? null);
    }).catch(reason => { if (live) { setError(reason instanceof Error ? reason.message : '无法打开学习项目，请检查本地服务。'); setErrorRetry(() => () => setRetry(v => v + 1)); } }).finally(() => { if (live) setLoading(false); });
    return () => { live = false; };
  }, [hash, retry]);
  useEffect(() => { const selected = progress?.assessments?.find(a => a.phase === phaseParam); if (selected && selected.id !== assessment?.id) setAssessment(selected); }, [phaseParam, progress, assessment?.id]);
  useEffect(() => { setReadAuthorized(false); }, [question?.id, assessment?.id]);
  useEffect(() => {
    if (view === 'learn' && assessment && question && itemParam !== question.id) {
      setParams({ pack: hash, view: 'learn', phase: assessment.phase, q: question.id }, { replace: true });
    }
  }, [view, assessment?.id, question?.id, itemParam, hash, setParams]);
  async function perform(label: string, action: () => Promise<void>) {
    if (lock.current) return; lock.current = true; setBusy(label); setError(''); setErrorRetry(null); setSuccess('');
    try { await action(); } catch (reason) { setError(`${label}未完成：${reason instanceof Error ? reason.message : '请重试，当前输入会保留。'}`); setErrorRetry(() => () => void perform(label, action)); } finally { lock.current = false; setBusy(''); }
  }
  function showItem(a: Assessment, id?: string, nextView = 'learn') { setParams({ pack: hash, view: nextView, phase: a.phase, ...(id ? { q: id } : {}) }); }
  async function refreshProgress() { setProgress(await rpc('PackageProgress', hash)); onProgress(); }
  async function start(phase: string) {
    await perform('打开学习阶段', async () => { const a = await rpc('StartAssessment', hash, phase); setAssessment(a); setDialog(''); showItem(a, a.item_ids?.find(id => !a.responses?.some(r => r.question_id === id))); await refreshProgress(); });
  }
  async function exportPack() { await perform('导出学习包', async () => { await download('/api/packages/export/' + hash, (pack?.id ?? 'learning-package') + '.zip'); setSuccess('学习包已交给浏览器下载，个人作答不包含在包中。'); }); }
  function next() { if (assessment) showItem(assessment, firstUnanswered); }
  const phase = suggestedPhase(progress ?? undefined, due);
  const phaseNav = <nav className="lp-phase-nav" aria-label="测评阶段">{phases.map((p, index) => <div key={p.id}><button disabled={Boolean(busy) || !phaseAvailable(progress, p.id, due)} aria-current={assessment?.phase === p.id ? 'step' : undefined} onClick={() => void start(p.id)}><span>{completed(progress, p.id) ? <Check size={14}/> : String(index + 1).padStart(2, '0')}</span>{p.label}</button><small>{completed(progress, p.id) ? '已完成' : phaseAvailable(progress, p.id, due) ? assessment?.phase === p.id ? '进行中' : '可以开始' : p.condition}</small></div>)}</nav>;
  const sourceList = <div className="lp-sources">{pack?.sources?.filter(source => !focus || lesson?.source_ids?.includes(source.id)).map(source => <article key={source.id}><h3>{source.title}</h3><p>{source.locator}</p>{/^https?:\/\//i.test(source.url) ? <a href={source.url} target="_blank" rel="noreferrer">打开原始资料 ↗</a> : <p>{source.url}</p>}<p className="lp-muted">{source.license}</p>{source.revision && <small>来源版本：{source.revision}</small>}</article>)}</div>;
  return <div className={focus ? 'lp-focus' : 'page lp-overview'}>
    {focus && <header className="lp-focus-header"><Link to={`/?pack=${hash}`} aria-label="返回项目"><ArrowLeft size={17} aria-hidden="true"/><span>返回项目</span></Link><h1>{pack?.title ?? '学习项目'}</h1><div><Link className="lp-button" to={`/records?pack=${hash}`}>学习记录</Link><button aria-label="项目更多操作" onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('more'); }}><MoreHorizontal size={21}/></button></div></header>}
    {error && !dialog && <div className="lp-notice lp-notice-error" role="alert"><p>{error}</p>{errorRetry && <button disabled={Boolean(busy)} onClick={errorRetry}>重试此操作</button>}</div>}{success && !dialog && <p className="lp-notice" role="status">{success}</p>}{loading && <p className="lp-loading" role="status">正在读取学习项目…</p>}
    {pack && progress && <>
      {!focus ? <>
        <header className="page-header"><div><Link className="lp-back" to="/"><ArrowLeft size={15}/>所有学习项目</Link><h1>{pack.title}</h1><p>学习、运行、检验，再把整个项目带走。</p></div><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('more'); }}><MoreHorizontal size={18}/>项目操作</button></header>
        {phaseNav}
        <section className="lp-continue"><h2>{progress.assessments?.length ? phase ? `接下来：${phaseName(phase)}` : completed(progress, 'review_7d') ? '七天复测已完成，查看学习结果' : '查看学习结果，等待到期复测' : '先试一题，了解自己的起点'}</h2><p>{pack.description}</p><p className="lp-muted">正式答案提交后保留原记录，不能覆盖。未提交的答案会在本机保存，你可以随时离开后继续。</p>{phase ? <button className="primary" disabled={Boolean(busy)} onClick={() => void start(phase)}><Play size={16}/>{progress.assessments?.find(a => a.phase === phase)?.responses?.length ? `继续${phaseName(phase)}` : `开始${phaseName(phase)}`}</button> : <Link className="primary" to={`/records?pack=${hash}`}>查看学习记录</Link>}</section>
        <div className="lp-overview-grid"><section><h2>技能与学习记录</h2><ul className="lp-skill-overview">{progress.skills?.map(skill => <li key={skill.id}><strong>{skill.title}</strong><span>{statusNames[skill.status] ?? skill.status}</span></li>)}</ul></section><section className="lp-package-about"><h2>关于这个学习包</h2><p>v{pack.version} · {pack.license}</p><p>{progress.reviewed ? `本机人工审核：${progress.reviewed_by}` : '教学内容待人工审核。自动评分只代表本题检查结果，按完整路线学习。'}</p>{progress.stale && <p className="lp-notice lp-notice-warning">来源或评分规则变化，历史结果待复查。</p>}<p>{pack.attribution}</p><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('sources'); }}>查看来源与许可</button><button onClick={onImport}><Upload size={16}/>导入另一个学习包</button></section></div>
      </> : <>
        <div className="lp-desktop-phases">{phaseNav}</div><button className="lp-mobile-stage" onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('phases'); }}>{phaseName(assessment?.phase ?? 'pretest')} · {question ? `${(assessment?.item_ids?.indexOf(question.id) ?? 0) + 1} / ${assessment?.item_ids?.length ?? 0}` : '阶段记录'}<span>查看阶段<ChevronDown size={15}/></span></button>
        {!assessment ? <section className="lp-stage-summary"><h2>从前测开始</h2><p>按实际答题了解自己的起点，无需配置模型。</p><button className="primary" onClick={() => void start('pretest')}>开始前测</button></section> : view === 'read' && lesson ? canRead ? <section className="lp-reading-layout"><article className="lp-reading-article" style={{ fontSize: reading.fontSize, lineHeight: reading.lineHeight }}><div className="lp-reading-toolbar"><button onClick={() => showItem(assessment, question?.id)}>返回作答</button><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('reading'); }}>字号与行距</button><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('sources'); }}>资料与来源</button></div><MarkdownContent content={lesson.lesson}/><button disabled={Boolean(busy) || progress.read_skill_ids?.includes(lesson.id)} onClick={() => void perform('标记已阅读', async () => { await rpc('MarkLessonRead', hash, lesson.id); await refreshProgress(); })}>{progress.read_skill_ids?.includes(lesson.id) ? '已记录阅读完成' : '标记已阅读'}</button><p className="lp-footnote">阅读完成与答题通过分别记录。</p></article><aside className="lp-reading-sources"><h2>资料与来源</h2>{sourceList}</aside></section> : <section className="lp-stage-summary"><h2>讲解需要记录辅助使用</h2><p>请返回当前题，使用提示后打开讲解。</p><button onClick={() => showItem(assessment, question?.id)}>返回作答</button></section> : question ? <AssessmentTask key={`${assessment.id}:${question.id}`} pack={pack} progress={progress} assessment={assessment} question={question} onAssessment={a => { setAssessment(a); showItem(a, question.id); }} onNext={next} onRead={() => { setReadAuthorized(true); showItem(assessment, question.id, 'read'); }} onRefresh={refreshProgress} onSources={() => setDialog('sources')}/> : assessment.status === 'completed' ? <section className="lp-stage-summary"><h2>本阶段已完成</h2><p>{independentCount(assessment)} 道独立通过 · {assessment.responses?.length ?? 0} 道已记录</p>{assessment.due_at && <p>七天复测：{dateLabel(assessment.due_at)}</p>}{assessment.phase === 'pretest' && <button className="primary" onClick={() => void start('practice')}>进入补缺练习<ArrowRight size={16}/></button>}{assessment.phase === 'practice' && <button className="primary" onClick={() => void start('posttest')}>开始独立后测<ArrowRight size={16}/></button>}<PackReport pack={pack} progress={progress}/></section> : null}
      </>}
      {dialog && <Dialog title={dialog === 'phases' ? '学习阶段' : dialog === 'sources' ? '资料与来源' : dialog === 'reading' ? '阅读设置' : '项目操作'} onClose={() => setDialog('')}>
        {error && <div className="lp-notice lp-notice-error" role="alert"><p>{error}</p>{errorRetry && <button disabled={Boolean(busy)} onClick={errorRetry}>重试此操作</button>}</div>}{success && <p className="lp-notice" role="status">{success}</p>}
        {dialog === 'phases' && phaseNav}{dialog === 'sources' && sourceList}
        {dialog === 'reading' && <div className="lp-reading-settings"><label>字号 {reading.fontSize}px<input type="range" min={14} max={26} value={reading.fontSize} onChange={event => reading.setFontSize(Number(event.target.value))}/></label><label>行距 {reading.lineHeight}<input type="range" min={1.5} max={2.2} step={0.05} value={reading.lineHeight} onChange={event => reading.setLineHeight(Number(event.target.value))}/></label></div>}
        {dialog === 'more' && <div className="lp-menu-actions"><button disabled={Boolean(busy)} onClick={() => void exportPack()}><Download size={17}/>导出学习包</button><p>带走内容、练习和评分资产；不包含个人作答或密钥。</p><Link className="lp-button" to={`/records?pack=${hash}`}>学习记录与个人导出<ArrowRight size={16}/></Link><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('sources'); }}><Info size={17}/>来源与许可</button><button onClick={onImport}><Upload size={17}/>导入学习包</button></div>}
      </Dialog>}
    </>}
  </div>;
}
