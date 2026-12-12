import { ArrowRight, Code2, Info, Lightbulb, Play } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { rpc, type learningpackGrade as Grade, type learningpackQuestion as Question } from '../../api/generated';
import { useLocalDraft } from '../../hooks/useLocalDraft';
import { Dialog } from '../Dialog';
import { MarkdownContent } from '../MarkdownContent';
import { ExampleData } from './ExampleData';
import { responseLabel, type Assessment, type Pack, type Progress } from './packUI';

export function AssessmentTask({ pack, progress, assessment, question, onAssessment, onNext, onRead, onRefresh, onSources }: {
  pack: Pack; progress: Progress; assessment: Assessment; question: Question;
  onAssessment: (a: Assessment) => void; onNext: () => void; onRead: () => void; onRefresh: () => Promise<void>; onSources: () => void;
}) {
  const draft = useLocalDraft(`package:${pack.content_hash}:${assessment.id}:${question.id}`);
  const response = assessment.responses?.find(r => r.question_id === question.id);
  const lesson = pack.skills?.find(s => s.id === question.skill_id);
  const [panel, setPanel] = useState('answer'); const [busy, setBusy] = useState(''); const [error, setError] = useState('');
  const [hint, setHint] = useState(''); const [trial, setTrial] = useState<{ answer: string; grade: Grade } | null>(null);
  const [dialog, setDialog] = useState(''); const [unknown, setUnknown] = useState(false); const [notice, setNotice] = useState('');
  const locked = useRef(false); const started = useRef(Date.now()); const heading = useRef<HTMLHeadingElement>(null);
  const live = useRef(true); const mobileHeading = useRef<HTMLHeadingElement>(null);
  const canRead = assessment.phase === 'practice' || assessment.status === 'completed' || Boolean(response) || Boolean(hint);
  useEffect(() => { live.current = true; (heading.current?.getClientRects().length ? heading.current : mobileHeading.current)?.focus({ preventScroll: true }); return () => { live.current = false; }; }, []);
  async function action(label: string, perform: () => Promise<void>) {
    if (locked.current) return; locked.current = true; setBusy(label); setError(''); setNotice('');
    try { await perform(); } catch (reason) { if (live.current) setError(reason instanceof Error ? reason.message : `${label}未完成，当前输入已保留。`); } finally { locked.current = false; if (live.current) setBusy(''); }
  }
  async function submit() {
    if (response || unknown || !draft.value.trim()) return;
    await action('提交答案', async () => {
      let a: Assessment;
      try { a = await rpc('SubmitAssessment', assessment.id, question.id, draft.value, Math.min(86400000, Date.now() - started.current)); if (!a.responses?.some(r => r.question_id === question.id)) throw new Error('服务未返回本题记录，请核对提交状态。'); }
      catch (reason) { setUnknown(true); throw reason; }
      draft.clear(); if (!live.current) return; onAssessment(a);
      try { await onRefresh(); } catch { setError('本题正式答案已经记录，进度暂未刷新。请重试读取进度。'); }
    });
  }
  async function reconcile() {
    await action('核对记录', async () => { const a = await rpc('GetAssessment', assessment.id); if (!live.current) return; onAssessment(a); setUnknown(false); if (a.responses?.some(r => r.question_id === question.id)) { draft.clear(); await onRefresh(); } else setNotice('尚无本题正式记录。输入已保留，可以再次提交。'); });
  }
  async function run() { const snapshot = draft.value; await action('试运行', async () => { const grade = await rpc('TryPractice', assessment.id, question.id, snapshot); if (live.current) setTrial({ answer: snapshot, grade }); }); }
  async function getHint(read = false) { await action('读取提示', async () => { const text = await rpc('AssessmentHint', assessment.id, question.id); if (!live.current) return; setHint(text); setDialog(''); if (read) onRead(); }); }
  function selectPanel(value: string) { if (value === 'lesson' && !canRead) { setDialog('assistance'); return; } setPanel(value); }
  const tabs = [['answer', '作答'], ['data', '示例数据'], ['lesson', '讲解与来源']];
  return <>
    <div className="lp-mobile-task-heading"><p>{lesson?.title}</p><h2 ref={mobileHeading} tabIndex={-1}>{question.prompt}</h2><p>{question.kind === 'self_check' ? '回答保存为待验证反馈。' : '保留全部结果与重复行，排序题同时检查行序。'}</p></div>
    <div className="lp-mobile-panels" role="tablist" aria-label="当前任务内容">{tabs.map(([value, label], index) => <button key={value} id={`lp-tab-${value}`} role="tab" aria-selected={panel === value} aria-controls={`lp-panel-${value}`} tabIndex={panel === value ? 0 : -1} onClick={event => { event.currentTarget.focus({ preventScroll: true }); selectPanel(value); }} onKeyDown={event => { if (!['ArrowRight', 'ArrowLeft', 'Home', 'End'].includes(event.key)) return; event.preventDefault(); const next = event.key === 'Home' ? 0 : event.key === 'End' ? 2 : (index + (event.key === 'ArrowRight' ? 1 : 2)) % 3; selectPanel(tabs[next][0]); document.getElementById(`lp-tab-${tabs[next][0]}`)?.focus(); }}>{label}</button>)}</div>
    <div className="lp-workspace" data-panel={panel}>
      <aside className="lp-instructions" id="lp-panel-data" aria-labelledby="lp-tab-data"><div className="lp-context-tabs"><span>任务与数据</span><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); if (canRead) onRead(); else setDialog('assistance'); }}>短讲解</button><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); onSources(); }}>资料与来源</button></div><div className="lp-task-description"><p className="lp-muted">{lesson?.title} · 第 {(assessment.item_ids?.indexOf(question.id) ?? 0) + 1} / {assessment.item_ids?.length} 题</p><h2 ref={heading} tabIndex={-1}>{question.prompt}</h2><p>{question.kind === 'self_check' ? '解释会保存为待验证反馈，不自动认定独立通过。' : '比较返回列与全部结果行；保留重复行和 NULL，排序题同时检查行序。'}</p></div><ExampleData question={question} onExpand={() => setDialog('data')}/><p className="lp-footnote"><Info size={16}/>{question.kind === 'self_check' ? '自检回答保存为待验证记录，需要人工或独立任务核验。' : '提交时还会使用独立评分数据。'}</p><p className="lp-footnote">{progress.reviewed ? '本机有人工审核记录' : '教学内容待人工审核'} · 评分不等同于完整学习效果。</p></aside>
      <section className="lp-answer-panel" id="lp-panel-answer" aria-labelledby="lp-tab-answer"><div className="lp-code-editor"><header><span><Code2 size={17}/>{question.kind === 'self_check' ? '你的解释' : 'query.sql'}</span><small role="status">{response ? '正式答案 · 已记录' : draft.saved ? '✓ 草稿已保存在本机' : '草稿暂未写入本机，请勿关闭页面'}</small></header><label className="lp-editor-label"><span className="sr-only">{question.kind === 'self_check' ? '你的解释' : '你的 SQL 查询'}</span><textarea name="answer" spellCheck={false} autoCapitalize="off" autoCorrect="off" value={response?.answer ?? draft.value} readOnly={Boolean(response)} disabled={Boolean(busy)} onChange={event => draft.setValue(event.target.value)} placeholder={question.kind === 'self_check' ? '写下自己的解释和例子…' : 'SELECT … FROM people WHERE …'} rows={7}/></label><footer><span>{question.kind === 'self_check' ? '自检回答 · 待验证' : 'SQLite · 只读查询'}</span>{!response && <button disabled={Boolean(busy) || !draft.value} onClick={event => { event.currentTarget.focus({ preventScroll: true }); setDialog('reset'); }}>重置答案</button>}</footer></div>
        {!response && <div className="lp-assistance-actions">{assessment.phase === 'practice' && question.kind !== 'self_check' && <button disabled={Boolean(busy) || !draft.value.trim()} onClick={() => void run()}><Play size={16}/>{busy === '试运行' ? '运行中…' : '试运行'}</button>}<button disabled={Boolean(busy)} onClick={() => void getHint()}><Lightbulb size={16}/>查看提示</button><small>提示和试运行会记录为辅助</small></div>}
        {error && !dialog && <div className="lp-notice lp-notice-error" role="alert"><p>{error}</p>{!unknown && <button onClick={() => void action('刷新进度', onRefresh)}>重试读取进度</button>}</div>}
        {notice && <p role="status" className="lp-notice">{notice}</p>}
        {hint && <div className="lp-notice lp-notice-info"><Lightbulb size={18}/><p>{hint}</p></div>}
        {trial && !response && <div role="status" className={`lp-feedback ${trial.answer !== draft.value ? 'stale' : trial.grade.correct && trial.grade.status === 'verified' ? 'passed' : 'needs-work'}`}><strong>{trial.answer !== draft.value ? '上次运行结果 · 答案已修改' : trial.grade.status !== 'verified' ? '运行结果待验证' : trial.grade.correct ? '试运行通过，尚未提交' : '试运行尚未通过'}</strong><p>{trial.grade.feedback}</p><small>{trial.answer !== draft.value ? '请重新运行以检查最新答案。' : '已使用辅助。正式提交通过后记为辅助后通过，不计入独立通过。'}</small></div>}
        {response && <div className={`lp-feedback ${response.correct && response.status === 'verified' ? 'passed' : 'needs-work'}`} role="status"><strong>已记录 · {responseLabel(response)}</strong><p>{response.feedback}</p><small>{response.hint_used ? '使用过提示或试运行，不计入独立通过。' : '未记录辅助使用。'} · 评分器 {response.grader_version || '未记录'}</small></div>}
        {unknown && <div className="lp-notice lp-notice-warning"><p>尚未确认提交结果。输入已保留，请先核对服务端记录。</p><button disabled={Boolean(busy)} onClick={() => void reconcile()}>核对提交状态</button></div>}
        <div className="lp-submit-bar"><div><strong>{response ? '本题结果与原答案已保存' : '准备好了再提交'}</strong><p>{response ? '查看反馈后，由你决定何时继续。' : '正式答案提交后保留原记录，不能覆盖。'}</p></div>{response ? <button className="primary" onClick={onNext}>{assessment.item_ids?.some(id => !assessment.responses?.some(r => r.question_id === id)) ? '下一题' : '查看阶段报告'}<ArrowRight size={16}/></button> : <button className="primary" disabled={Boolean(busy) || !draft.value.trim() || unknown} onClick={() => void submit()}>{busy === '提交答案' ? '正在评分…' : '提交本题'}<ArrowRight size={16}/></button>}</div>
      </section>
      <section className="lp-mobile-lesson" id="lp-panel-lesson" aria-labelledby="lp-tab-lesson">{canRead && lesson ? <><MarkdownContent content={lesson.lesson}/><button onClick={onRead}>专注阅读</button><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); onSources(); }}>查看来源</button></> : <p>查看讲解会记录辅助，请先确认使用提示。</p>}</section>
    </div>
    {dialog && <Dialog title={dialog === 'data' ? '全部示例数据' : dialog === 'reset' ? '重置当前草稿' : '查看讲解会记录辅助'} onClose={() => setDialog('')}>
      {error && <div className="lp-notice lp-notice-error" role="alert"><p>{error}</p></div>}
      {dialog === 'data' && <ExampleData question={question} full/>}
      {dialog === 'reset' && <><p>清除本题未提交的草稿。已经记录的正式答案不会改变。</p><button className="primary" onClick={() => { draft.clear(); setTrial(null); setDialog(''); }}>清除当前草稿</button></>}
      {dialog === 'assistance' && <><p>前测和后测中查看讲解会记录辅助。通过后将显示辅助后通过，不计入独立通过。</p><button className="primary" disabled={Boolean(busy)} onClick={() => void getHint(true)}>使用提示并阅读讲解</button></>}
    </Dialog>}
  </>;
}
