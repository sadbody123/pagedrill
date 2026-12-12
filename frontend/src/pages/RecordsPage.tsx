import { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { rpc } from '../api/generated';
import { loadCatalog, type Pack, type Progress, type Summary } from '../components/learning/packUI';
import { PackReport } from '../components/learning/PackReport';
import '../styles/learning.css';

export function RecordsPage() {
  const [params, setParams] = useSearchParams(); const [packs, setPacks] = useState<Summary[]>([]);
  const [pack, setPack] = useState<Pack | null>(null); const [progress, setProgress] = useState<Progress | null>(null);
  const [error, setError] = useState(''); const [loading, setLoading] = useState(true); const [retry, setRetry] = useState(0);
  const hash = params.get('pack') ?? '';
  useEffect(() => { let live = true; setLoading(true); setError(''); void loadCatalog().then(async catalog => {
    const selected = catalog.packs.find(p => p.hash === hash) ?? catalog.packs[0];
    if (!live) return; setPacks(catalog.packs); setPack(null); setProgress(null);
    if (!selected) return;
    const [content, state] = await Promise.all([rpc('GetPackage', selected.hash), catalog.progress[selected.hash] ? Promise.resolve(catalog.progress[selected.hash]) : rpc('PackageProgress', selected.hash)]);
    if (live) { setPack(content); setProgress(state); }
  }).catch(reason => { if (live) setError(reason instanceof Error ? reason.message : '无法读取学习记录'); }).finally(() => { if (live) setLoading(false); }); return () => { live = false; }; }, [hash, retry]);
  if (window.go?.main?.App) return <div className="page"><h1>学习记录</h1><p>当前桌面入口保留课程与探索记录。</p><Link to="/history">打开课程记录 →</Link></div>;
  return <div className="page lp-records-page"><header className="page-header"><div><h1>学习记录</h1><p>看清做过什么，以及还需要练习什么。</p></div><Link to="/history">旧版课程与探索记录 →</Link></header>
    {packs.length > 1 && <label>学习项目<select value={pack?.content_hash ?? hash} onChange={event => setParams({ pack: event.target.value })}>{packs.map(p => <option key={p.hash} value={p.hash}>{p.title} · v{p.version}</option>)}</select></label>}
    {loading && <p role="status">正在读取真实作答记录…</p>}
    {error && <div className="lp-notice lp-notice-error" role="alert">{error}<button onClick={() => setRetry(v => v + 1)}>重试读取</button></div>}
    {!loading && !error && pack && progress && <PackReport key={pack.content_hash} pack={pack} progress={progress}/>}
    {!loading && !error && !pack && <div className="empty"><h2>还没有学习项目</h2><Link className="primary" to="/">开始一个学习项目</Link></div>}
  </div>;
}
