import { ArrowRight, BookOpen, Check, Database, FilePlus2, Upload } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { request } from '../api/generated';
import { ProjectWorkspace } from '../components/learning/ProjectWorkspace';
import { completed, dateLabel, loadCatalog, phaseName, phases, suggestedPhase, type Summary } from '../components/learning/packUI';
import '../styles/learning.css';
import '../styles/projects.css';

export function PackagesPage() {
  const [params, setParams] = useSearchParams(); const hash = params.get('pack') ?? '';
  const [catalog, setCatalog] = useState<Awaited<ReturnType<typeof loadCatalog>> | null>(null);
  const [loading, setLoading] = useState(true); const [error, setError] = useState(''); const [importing, setImporting] = useState(false);
  const upload = useRef<HTMLInputElement>(null); const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  async function refresh() {
    setLoading(true); setError('');
    try { const value = await loadCatalog(); if (mounted.current) setCatalog(value); }
    catch (reason) { if (mounted.current) setError(reason instanceof Error ? reason.message : '无法读取学习项目，请检查本地服务。'); }
    finally { if (mounted.current) setLoading(false); }
  }
  useEffect(() => { void refresh(); }, []);
  async function importFile(file: File) {
    if (importing) return; setImporting(true); setError('');
    try { const response = await request('/api/packages/import', { method: 'POST', body: file }); const pack = await response.json() as Summary; setParams({ pack: pack.hash }); await refresh(); }
    catch (reason) { setError('学习包未能导入：' + (reason instanceof Error ? reason.message : '请选择完整的学习包。')); }
    finally { setImporting(false); }
  }
  const next = catalog?.packs.find(p => catalog.reviews.some(r => r.hash === p.hash)) ?? catalog?.packs.find(p => catalog.progress[p.hash]?.assessments?.some(a => a.status === 'active')) ?? catalog?.packs[0];
  const state = next ? catalog?.progress[next.hash] : undefined;
  const due = Boolean(next && catalog?.reviews.some(r => r.hash === next.hash)); const phase = suggestedPhase(state, due); const active = state?.assessments?.find(a => a.phase === phase);
  const started = Boolean(state?.assessments?.length);
  const reviewDate = state?.assessments?.find(a => a.phase === 'posttest')?.due_at;
  const waiting = !phase && reviewDate && !completed(state, 'review_7d');
  const sql = next?.id === 'sql-foundations';
  const note = !state ? '打开项目，查看详细进度。'
    : due ? '距离后测已满七天。用一组新任务检验记忆。'
    : active ? `${phaseName(phase)} · 已记录 ${active.responses?.length ?? 0} / ${active.item_ids?.length ?? 0} 题`
    : waiting ? `下次复测开放时间 · ${dateLabel(reviewDate)}`
    : started ? phase ? `已完成上一阶段，接下来是${phaseName(phase)}。` : '四个阶段已完成。可以回顾作答与反馈。'
    : sql ? '从一条查询开始，在本机练习过滤、连接和聚合。' : '先完成前测，再按技能逐项练习。';
  return <>
    <input ref={upload} type="file" hidden accept=".zip,.json" aria-label="导入学习包文件" onChange={event => { const file = event.target.files?.[0]; if (file) void importFile(file); event.target.value = ''; }}/>
    {error && <div className="lp-notice lp-notice-error" role="alert"><p>{error}</p><button onClick={() => void refresh()}>重试读取</button><button onClick={() => upload.current?.click()}>重新选择文件</button></div>}
    {hash ? <ProjectWorkspace key={hash} hash={hash} onImport={() => upload.current?.click()} onProgress={() => void refresh()}/> : <div className="page lp-projects-page">
      <header className="page-header">
        <h1>学习项目</h1>
        <button disabled={importing} onClick={() => upload.current?.click()}><Upload size={16} aria-hidden="true"/>{importing ? '正在导入…' : '导入学习包'}</button>
      </header>
      {loading && !catalog && <p role="status">正在读取本机学习项目…</p>}
      {catalog?.failures.length ? <p className="lp-notice lp-notice-warning">部分进度未能读取：{catalog.failures.join('、')}。<button onClick={() => void refresh()}>重试读取进度</button></p> : null}
      {next && <section className="lp-continue lp-feature" aria-labelledby="featured-project">
        <div className="lp-feature-top">
          <div className="lp-feature-copy">
            <div className="lp-feature-label">
              {sql ? <Database size={16}/> : <BookOpen size={16}/>}
              {next.stale ? '历史版本 · 结果待复查' : due ? '复测已到期' : started ? phase ? '继续上次的项目' : '阶段回顾' : sql ? 'SQL 练习 · 无需配置模型' : '本地学习包'}
            </div>
            <h2 id="featured-project">{next.title}</h2>
            <p>{note}</p>
            <Link className="primary" to={`/?pack=${next.hash}${active?.status === 'active' ? '&view=learn&phase=' + phase : ''}`}>
              {started ? phase ? '继续学习' : '查看项目' : '开始学习'}<ArrowRight size={17} aria-hidden="true"/>
            </Link>
          </div>
          <PageStudy />
        </div>
        <ol className="lp-evidence-trail" aria-label="学习阶段">{phases.map((p, index) => {
          const done = completed(state, p.id);
          const current = state && phase === p.id;
          return <li key={p.id} className={done ? 'complete' : ''} aria-current={current ? 'step' : undefined}>
            <span className="lp-step-number" aria-hidden="true">{done ? <Check size={15}/> : String(index + 1).padStart(2, '0')}</span>
            <div><strong>{p.label}</strong><small>{done ? '已完成' : current ? active ? '进行中' : '可以开始' : p.condition}</small></div>
          </li>;
        })}</ol>
      </section>}
      <section className="lp-material-entry">
        <FilePlus2 size={22} aria-hidden="true"/>
        <div><h2>用自己的资料创建项目</h2><p>导入文档，生成可编辑的待验证草稿。</p></div>
        <Link className="lp-button" to="/explore">使用我的资料<ArrowRight size={16} aria-hidden="true"/></Link>
      </section>
      <section className="lp-project-list"><header className="lp-section-heading"><h2>我的项目</h2><span>{catalog?.packs.length ?? 0} 个项目</span></header>{catalog?.packs.map(pack => <article key={pack.hash}>{pack.id === 'sql-foundations' ? <Database size={21}/> : <BookOpen size={21}/>}<div><h3>{pack.title}</h3><p>v{pack.version} · {pack.reviewed ? '本机有人工审核记录' : '教学内容待人工审核'}{pack.stale ? ' · 历史结果待复查' : ''}</p></div><Link className="lp-button" to={`/?pack=${pack.hash}`}>项目详情<ArrowRight size={16}/></Link></article>)}{!loading && !error && !catalog?.packs.length && <div className="empty"><h3>导入一个学习包，开始实际任务</h3><button className="primary" onClick={() => upload.current?.click()}>导入学习包</button></div>}</section>
    </div>}
  </>;
}

// A fan of folded pages. Kept out of the accessibility tree and offline by design.
function PageStudy() {
  return <svg viewBox="0 0 390 216" className="lp-page-study" aria-hidden="true" focusable="false">
    <g fill="none" stroke="currentColor" strokeWidth=".9" strokeLinejoin="round">
      {Array.from({ length: 32 }, (_, i) => {
        const t = i / 31;
        const bend = Math.sin(t * Math.PI);
        return <path key={i} d={`M ${22 + 98*t} ${121 - 97*t}
          C ${86 + 100*t} ${114 - 98*t} ${104 + 70*t} ${182 - 84*t - 18*bend} ${172 + 50*t} ${190 - 85*t}
          C ${240 + 42*t} ${199 - 80*t + 24*bend} ${272 + 26*t} ${97 - 52*t} ${364 - 38*t} ${99 - 65*t}
          l 0 6
          C ${272 + 26*t} ${103 - 52*t} ${240 + 42*t} ${205 - 80*t + 24*bend} ${172 + 50*t} ${196 - 85*t}
          C ${104 + 70*t} ${188 - 84*t - 18*bend} ${86 + 100*t} ${120 - 98*t} ${22 + 98*t} ${127 - 97*t} Z`} />;
      })}
    </g>
  </svg>;
}
