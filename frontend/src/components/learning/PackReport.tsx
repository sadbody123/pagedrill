import { ChevronRight, Download, Info } from 'lucide-react';
import { useState } from 'react';
import { download } from '../../api/http';
import { dateLabel, independentCount, phaseName, responseLabel, statusNames, type Pack, type Progress } from './packUI';

export function PackReport({ pack, progress, onOpen }: { pack: Pack; progress: Progress; onOpen?: (phase: string) => void }) {
  const [expanded, setExpanded] = useState(''); const [error, setError] = useState(''); const [exporting, setExporting] = useState(false);
  const assessments = progress.assessments ?? []; const latest = assessments.at(-1);
  async function exportRecords() { setExporting(true); setError(''); try { await download('/api/progress/export/' + pack.content_hash, 'personal-learning-records.json'); } catch (reason) { setError(reason instanceof Error ? reason.message : '下载失败，请重试导出'); } finally { setExporting(false); } }
  return <section className="lp-report" aria-label="项目学习记录">
    <header className="lp-section-heading"><div><h2>{pack.title}</h2><p>v{pack.version} · {progress.reviewed ? '本机有人工审核记录' : '教学内容待人工审核'}</p></div><button onClick={exportRecords} disabled={exporting}><Download size={16}/>{exporting ? '正在导出…' : '导出个人记录'}</button></header>
    {error && <div className="lp-notice lp-notice-error" role="alert">{error}<button onClick={exportRecords}>重试导出</button></div>}
    {progress.stale && <p className="lp-notice lp-notice-warning"><Info size={18}/>包或评分规则已有变化，历史结果待复查。</p>}
    <div className="lp-result-summary"><h3>{latest ? `${phaseName(latest.phase)}${latest.status === 'completed' ? '已完成' : '进行中'}` : '还没有正式作答记录'}</h3>
      <p>{latest ? `${independentCount(latest)} 道独立通过 · ${latest.responses?.filter(r => r.correct && r.hint_used && r.status === 'verified').length ?? 0} 道辅助后通过 · ${latest.responses?.length ?? 0} 道已记录` : '开始前测，用实际任务了解自己的起点。'}</p>
      {assessments.find(a => a.phase === 'posttest' && a.due_at)?.due_at && <p className="lp-muted">七天复测：{dateLabel(assessments.find(a => a.phase === 'posttest')!.due_at)}</p>}
      {onOpen && <button onClick={() => onOpen(latest?.phase ?? 'pretest')}>查看题目与反馈<ChevronRight size={16}/></button>}
    </div>
    <div className="lp-table-scroll"><table className="lp-evidence-table"><caption>各项技能的作答证据</caption><thead><tr><th>技能</th><th>当前记录</th><th>阅读</th><th>作答记录</th></tr></thead><tbody>{pack.skills?.map(skill => {
      const result = progress.skills?.find(s => s.id === skill.id);
      return <tr key={skill.id}><th scope="row">{skill.title}</th><td>{statusNames[result?.status ?? 'untested'] ?? '待复查'}</td><td>{progress.read_skill_ids?.includes(skill.id) ? '已阅读' : '未标记'}</td><td><button aria-expanded={expanded === skill.id} onClick={() => setExpanded(expanded === skill.id ? '' : skill.id)}>查看作答<ChevronRight size={14}/></button></td></tr>;
    })}</tbody></table></div>
    {expanded && <section className="lp-answer-history" aria-label="技能作答详情"><h3>{pack.skills?.find(s => s.id === expanded)?.title} · 作答详情</h3>{assessments.map(assessment => {
      const responses = assessment.responses?.filter(r => pack.questions?.find(q => q.id === r.question_id)?.skill_id === expanded) ?? [];
      return <section key={assessment.id}><h4>{phaseName(assessment.phase)}</h4>{responses.length ? responses.map(response => <article key={response.question_id}><h5>{pack.questions?.find(q => q.id === response.question_id)?.prompt}</h5><p><span className="lp-status">{responseLabel(response)}</span> · {dateLabel(response.created_at)}</p><pre>{response.answer}</pre><p>{response.feedback}</p><small>辅助使用：{response.hint_used ? '有' : '无'} · 评分器 {response.grader_version || '未记录'} · 题目 {response.question_id} · 包 v{pack.version}</small></article>) : <p className="lp-muted">本阶段尚无该技能的作答记录。</p>}</section>;
    })}</section>}
    <p className="lp-footnote"><Info size={16}/>阅读完成、辅助后通过、独立通过分别记录。以上是题目记录，不代表经过校准的掌握度。</p>
  </section>;
}
