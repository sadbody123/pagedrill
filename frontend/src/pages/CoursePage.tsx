import {
  ArrowLeft,
  ArrowRight,
  Check,
  ExternalLink,
  FileText,
  PanelRight,
  Presentation,
  RotateCcw,
  Type,
  X,
} from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useParams, useSearchParams } from 'react-router-dom';
import { download } from '../api/http';
import { desktop } from '../api/wails';
import type { Concept, CourseRecord, PracticeResult, PracticeSession } from '../api/types';
import { AssessmentAnswer, hasAnswer, type AnswerValue } from '../components/AssessmentAnswer';
import { MarkdownContent } from '../components/MarkdownContent';
import { useLocalDraft } from '../hooks/useLocalDraft';
import { useReadingPreferences } from '../hooks/useReadingPreferences';
import { useAppStore } from '../store/appStore';
import { sourceBody, sourceLocator, sourcePlace } from './sourceLocator';
import '../styles/legacy-ui.css';

const EMPTY_CONCEPTS: Concept[] = [];

type PracticeSubmission = { answer: AnswerValue; durationMs: number };
type PracticeDraft = { practice: PracticeSession | null; answer: AnswerValue; result: PracticeResult | null; submission: PracticeSubmission | null };

function validPracticeAnswer(value: unknown): value is AnswerValue {
  return value === null || typeof value === 'string' || typeof value === 'boolean' || (Array.isArray(value) && value.every(entry => typeof entry === 'string'));
}

function readPractice(raw: string, courseId: string, pageId: string): PracticeDraft {
  const empty = { practice: null, answer: null, result: null, submission: null };
  try {
    const parsed = JSON.parse(raw) as PracticeDraft;
    const practice = parsed.practice;
    if (!practice || practice.course_id !== courseId || practice.page_id !== pageId || !Array.isArray(practice.items) || !practice.items.length) return empty;
    const answer = parsed.answer;
    if (!validPracticeAnswer(answer)) return empty;
    const submission = parsed.submission && validPracticeAnswer(parsed.submission.answer) && hasAnswer(parsed.submission.answer) && Number.isFinite(parsed.submission.durationMs) && parsed.submission.durationMs >= 0 && parsed.submission.durationMs <= 86_400_000 ? parsed.submission : null;
    return { practice, answer: submission?.answer ?? answer, result: parsed.result?.grade ? parsed.result : null, submission: parsed.result?.grade ? null : submission };
  } catch { return empty; }
}

function CoursePractice({ courseId, pageId, pageTitle, onNotice }: { courseId: string; pageId: string; pageTitle: string; onNotice: (value: string) => void }) {
  const draft = useLocalDraft(`legacy-practice:${courseId}:${pageId}`);
  const state = useMemo(() => readPractice(draft.value, courseId, pageId), [draft.value, courseId, pageId]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const opened = useRef(Date.now());
  const refresh = useAppStore(store => store.refresh);
  const modelReady = useAppStore(store => store.bootstrap?.model_ready);
  function change(update: Partial<PracticeDraft>) { draft.setValue(JSON.stringify({ ...state, ...update })); }
  async function start() {
    if (busy) return;
    setBusy(true); setError('');
    try {
      const practice = await desktop().StartPractice(courseId, pageId);
      draft.setValue(JSON.stringify({ practice, answer: null, result: null, submission: null }));
      opened.current = Date.now();
    } catch (reason) { setError(reason instanceof Error ? reason.message : '练习生成失败，请检查模型与当前页证据。'); }
    finally { setBusy(false); }
  }
  async function submit() {
    const item = state.practice?.items[0];
    if (!state.practice || !item || !hasAnswer(state.answer) || busy || state.result) return;
    setBusy(true); setError('');
    // Persist the exact request before sending. If the reply is lost, replaying
    // this snapshot cannot pair a new answer with the server's older grade.
    const submission = state.submission ?? { answer: state.answer, durationMs: Math.min(86_400_000, Date.now() - opened.current) };
    draft.setValue(JSON.stringify({ ...state, answer: submission.answer, submission }));
    try {
      const result = await desktop().SubmitPractice({ practice_id: state.practice.id, item_id: item.id, response: submission.answer, duration_ms: submission.durationMs });
      draft.setValue(JSON.stringify({ ...state, answer: submission.answer, result, submission: null }));
      await refresh();
      onNotice(`“${pageTitle}”的练习反馈已记录；阅读与练习不代表完成了独立后测。`);
    } catch (reason) { setError(reason instanceof Error ? reason.message : '尚未确认提交结果，原提交答案已保留，请先核对状态。'); }
    finally { setBusy(false); }
  }
  return <section className="practice-block" aria-label="本页练习">
    <div className="practice-heading"><div><h2>本页练习（非独立后测）</h2><p>生成的题目与参考答案仍需审核。</p></div>
      {!state.practice && <button className="practice-start" disabled={busy || modelReady === false} onClick={start}>{busy ? '生成中…' : '开始'}</button>}
    </div>
    {!state.practice && modelReady === false && <p className="legacy-model-required">生成本页练习需要模型。<Link to="/settings">配置模型与连接</Link>后再开始。</p>}
    {state.practice?.items[0] && <div className="practice-question"><p>{state.practice.items[0].stem}</p>
      <AssessmentAnswer key={state.practice.items[0].id} item={state.practice.items[0]} value={state.answer} onChange={answer => change({ answer })} disabled={busy || Boolean(state.result) || Boolean(state.submission)} compact />
      {!state.result && <><p className="legacy-draft-state" role="status">{state.submission ? '尚未确认提交结果。原提交答案已锁定，核对时会使用同一份答案。' : draft.saved ? '答案草稿已保存在本机' : '草稿暂未保存到磁盘，请保留此页面'}</p>{state.submission && !draft.saved && <p className="legacy-draft-state">原提交快照暂未写入本机，请保留此页面。</p>}<button className="practice-submit" disabled={!hasAnswer(state.answer) || busy} onClick={submit}>{busy ? '正在提交…' : state.submission ? '核对提交状态' : '提交答案'}</button></>}
    </div>}
    {error && <p className="error" role="alert">{error}</p>}
    {state.result && <div className={state.result.grade.correct ? 'practice-result correct' : 'practice-result incorrect'} role="status"><strong>{state.result.grade.correct ? '与参考答案一致' : '继续巩固'}</strong><span>{state.result.grade.explanation || '请对照本页资料检查自己的答案。'}</span><span>{state.result.grade.updates_bkt ? '已记录为旧版学习规则的实验结果，不代表新学习包验证' : '参考答案待审核；结果不用于自动跳过'}</span></div>}
  </section>;
}

export function CoursePage() {
  const { courseId = '' } = useParams();
  const [course, setCourse] = useState<CourseRecord | null>(null);
  const [params, setParams] = useSearchParams();
  const selectedPage = params.get('page') || '';
  const [parallel, setParallel] = useState(false);
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  const [loadError, setLoadError] = useState('');
  const [reload, setReload] = useState(0);
  const sourcePanel = useRef<HTMLElement>(null);
  const sourceButton = useRef<HTMLButtonElement>(null);
  const preferences = useReadingPreferences();
  const concepts = useAppStore((state) => state.bootstrap?.learning_map.concepts) ?? EMPTY_CONCEPTS;
  const refresh = useAppStore((state) => state.refresh);

  useEffect(() => {
    let active = true;
    setCourse(null); setLoadError(''); setNotice('');
    void desktop().GetCourse(courseId).then(record => {
      if (!active) return;
      setCourse(record);
      if (!selectedPage) {
        try {
          const saved = localStorage.getItem(`course:legacy-position:${courseId}`);
          if (saved && record.pages.some(item => item.id === saved && item.route_state !== 'skipped')) {
            setParams(current => { const next = new URLSearchParams(current); next.set('page', saved); return next; }, { replace: true });
          }
        } catch { /* Reading remains available when storage is unavailable. */ }
      }
    }).catch(reason => { if (active) setLoadError(reason instanceof Error ? reason.message : '无法读取课程'); });
    return () => { active = false; };
  }, [courseId, reload]);

  const pages = useMemo(
    () => course?.pages.filter((page) => page.route_state !== 'skipped') || [],
    [course],
  );
  const index = Math.max(0, pages.findIndex(item => item.id === selectedPage));
  const page = pages[index];
  const evidence = page?.evidence_refs[0];
  const source = sourceLocator(evidence);
  const place = sourcePlace(evidence);
  const originalText = sourceBody(evidence);

  useEffect(() => { if (page) { try { localStorage.setItem(`course:legacy-position:${courseId}`, page.id); } catch { /* Position remains in the URL. */ } } }, [courseId, page?.id]);
  useEffect(() => { setNotice(''); }, [page?.id]);
  useEffect(() => { if (parallel && window.matchMedia('(max-width: 1050px)').matches) sourcePanel.current?.focus(); }, [parallel]);
  function goToPage(id: string) { setParams(current => { const next = new URLSearchParams(current); next.set('page', id); return next; }, { replace: true }); }
  function closeSource() { setParallel(false); sourceButton.current?.focus(); }

  async function completeCurrent() {
    if (!course || !page || page.completed || busy) return;
    setBusy(true);
    try {
      const result = await desktop().CompletePage(course.id, page.id);
      setCourse(result.course);
      if (result.warning) {
        setNotice(result.warning);
      } else if (result.route_revised) {
        setNotice('已记录阅读完成，后续旧版路线已更新。阅读完成不等同于独立通过。');
      } else setNotice('已记录阅读完成。你可以继续下一页，也可以回看当前内容。');
    } catch {
      setNotice('页面完成状态保存失败，请重试。');
    } finally {
      setBusy(false);
    }
  }

  async function openDocument() {
    if (!evidence) return;
    try {
      await desktop().OpenDocument(evidence.document_id);
      setNotice(`已打开保存的原件。${source}`);
    } catch {
      setNotice('无法打开原始资料，文件可能已移动或损坏。');
    }
  }

  async function restoreConcept(id: string) {
    try {
      await desktop().ForceConcept(id, true);
      await refresh();
      setNotice('该概念已加入路线，后续页面将在完成当前页后更新。');
    } catch {
      setNotice('概念路线更新失败，请重试。');
    }
  }

  if (!course) {
    return (
      <div className="page empty">
        <FileText size={30} />
        <h2>{loadError ? '无法读取课程' : '正在读取课程…'}</h2>
        {loadError && <><p role="alert">{loadError}</p><button onClick={() => setReload(value => value + 1)}>重试读取</button><Link to="/history">返回旧版记录</Link></>}
      </div>
    );
  }

  if (!page) {
    return (
      <div className="page empty history-empty">
        <Check size={32} />
        <h2>历史路线没有待学页面</h2>
        <p>这是旧版规则产生的路线，不代表已经验证学习效果。诊断摘要和个性化路线仍已写入 PPTX，你也可以在学习地图中强制加入任一概念继续探索。</p>
        <div className="backup-actions">
          {course.pptx_path && <button className="primary" onClick={() => desktop().OpenCoursePPTX(course.id).catch(reason => setNotice(reason instanceof Error ? reason.message : '无法打开诊断 PPTX。'))}><Presentation size={17}/>打开诊断 PPTX</button>}
          <Link className="primary" to="/map">查看学习地图</Link>
        </div>
        {notice && <p role="status">{notice}</p>}
      </div>
    );
  }

  return (
    <div className="player legacy-player">
      <header className="player-bar">
        <Link to="/history" title="返回旧版记录" aria-label="返回旧版记录">
          <ArrowLeft size={18} />
        </Link>
        <div>
          <strong>{course.title}</strong>
          <small>
            旧版课程草稿 · 路线 v{course.plan_revision} · 第 {index + 1}/{pages.length} 页
          </small>
        </div>
        <div className="player-actions">
          {!window.go?.main?.App&&<button onClick={()=>download("/api/courses/export/"+course.id,"learning-draft.zip").catch(e=>setNotice(e.message))}>导出学习包草稿</button>}
          {course.pptx_path && (
            <button
              title="打开个性化 PPTX"
              aria-label="打开个性化 PPTX"
              onClick={() => desktop().OpenCoursePPTX(course.id).catch(() => setNotice('无法打开当前 PPTX。'))}
            >
              <Presentation size={18} />
            </button>
          )}
          <button
            ref={sourceButton}
            title="资料并排阅读"
            aria-label="资料并排阅读"
            aria-expanded={parallel}
            aria-controls="legacy-source-reader"
            className={parallel ? 'active' : ''}
            onClick={() => parallel ? closeSource() : setParallel(true)}
          >
            <PanelRight size={18} />
          </button>
        </div>
      </header>
      {notice && <div className="route-notice" role="status">{notice}</div>}
      <div className={`player-grid ${parallel ? 'parallel' : ''}`}>
        <aside className="chapter-rail" aria-label="课程章节">
          <h2>学习路线</h2>
          {pages.map((item, pageIndex) => (
            <button
              key={item.id}
              className={`${index === pageIndex ? 'active' : ''} ${item.completed ? 'completed' : ''}`}
              aria-current={index === pageIndex ? 'page' : undefined}
              onClick={() => goToPage(item.id)}
            >
              <code>{String(pageIndex + 1).padStart(2, '0')}</code>
              <span>{item.title}</span>
              {item.completed && <Check size={13} />}
            </button>
          ))}
        </aside>
        <section className="lesson-stage" aria-label="学习内容">
          <div className="legacy-reading-toolbar">
            <label className="legacy-chapter-select"><span>当前章节</span><select value={page.id} onChange={event => goToPage(event.target.value)}>{pages.map((item, pageIndex) => <option value={item.id} key={item.id}>{pageIndex + 1}. {item.title}{item.completed ? ' · 已阅读' : ''}</option>)}</select></label>
            <details className="legacy-reading-settings"><summary><Type size={16}/>阅读设置</summary><div><label>字号 <input type="range" min="14" max="26" value={preferences.fontSize} onChange={event => preferences.setFontSize(Number(event.target.value))}/><output>{preferences.fontSize}px</output></label><label>行距 <input type="range" min="1.5" max="2.2" step="0.05" value={preferences.lineHeight} onChange={event => preferences.setLineHeight(Number(event.target.value))}/><output>{preferences.lineHeight.toFixed(2)}</output></label></div></details>
          </div>
          <article className="lesson-page" style={{ fontSize: preferences.fontSize, lineHeight: preferences.lineHeight }}>
            <span className="annotation">旧版学习单元</span>
            <h1>{page.title}</h1>
            <ul>{page.bullets.map((line, bulletIndex) => <li key={`${bulletIndex}-${line}`}><MarkdownContent content={line}/></li>)}</ul>
            <footer>{source}</footer>
          </article>
          <nav aria-label="课程翻页">
            <button disabled={index === 0} onClick={() => goToPage(pages[index - 1].id)} title="上一页" aria-label="上一页">
              <ArrowLeft size={18} />
            </button>
            <button className="legacy-mark-read" disabled={page.completed || busy} onClick={completeCurrent}>{busy ? '正在保存…' : page.completed ? '已记录阅读完成' : '标记已阅读'}</button>
            <span>{index + 1} / {pages.length}</span>
            <button
              disabled={index >= pages.length - 1}
              onClick={() => goToPage(pages[index + 1].id)}
              title="下一页"
              aria-label="下一页"
            >
              <ArrowRight size={18} />
            </button>
          </nav>
        </section>
        <aside className="legacy-side-panel">
        {parallel && (
          <section id="legacy-source-reader" ref={sourcePanel} tabIndex={-1} className="source-reader" aria-label="原始资料预览" onKeyDown={event=>{if(event.key==='Escape')closeSource()}}>
            <header>
              <FileText size={17} />
              <strong>原始资料</strong>
              <button title="关闭资料预览" aria-label="关闭资料预览" onClick={closeSource}>
                <X size={17} />
              </button>
            </header>
            <div className="source-page">
              <small>{source}</small>
              <h2>{evidence?.heading}</h2>
              <p>{originalText}</p>
              <button onClick={openDocument} disabled={!evidence}><ExternalLink size={15}/>打开保存的原件</button>
            </div>
          </section>
        )}
        <section className="evidence-panel">
          <span className="annotation">来源与历史记录</span>
          <article>
            <strong>{source}</strong>
            <p>{originalText}</p>
            <button onClick={openDocument} disabled={!evidence}>
              <ExternalLink size={14} />{place ? `打开原件（${place}）` : '打开原件'}
            </button>
          </article>
          <h2>历史概念记录</h2>
          {concepts.filter((concept) => page.concept_ids.includes(concept.id)).map((concept) => (
            <div className="mastery-row" key={concept.id}>
              <span>{concept.name}</span>

              <code>历史实验记录</code>
              {concept.state === 'mastered' && (
                <button title="仍加入路线" aria-label={`将${concept.name}加入旧版路线`} onClick={() => restoreConcept(concept.id)}>
                  <RotateCcw size={13} />
                </button>
              )}
            </div>
          ))}
          <CoursePractice key={`${course.id}:${page.id}`} courseId={course.id} pageId={page.id} pageTitle={page.title} onNotice={setNotice}/>
        </section>
        </aside>
      </div>
    </div>
  );
}
