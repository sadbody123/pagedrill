import { ArrowRight, Clock3, FileText, Search } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { desktop } from '../api/wails';
import type { CourseRecord, DiscoverySummary } from '../api/types';

export function HistoryPage() {
  const [courses, setCourses] = useState<CourseRecord[]>([]);
  const [discoveries, setDiscoveries] = useState<DiscoverySummary[]>([]);
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    let active = true;
    void Promise.all([desktop().ListCourses(), desktop().ListDiscoveries()]).then(([items, sessions]) => {
      if (!active) return;
      setCourses(items); setDiscoveries(sessions); setSelected(items[0]?.id || '');
    }).catch((reason) => { if (active) setError(reason instanceof Error ? reason.message : '无法加载学习历史'); });
    return () => { active = false; };
  }, []);
  const filtered = useMemo(() => courses.filter((course) => course.title.toLowerCase().includes(query.toLowerCase())), [courses, query]);
  const active = courses.find((course) => course.id === selected);
  return <div className="page">
    <header className="page-header compact"><div><p className="eyebrow">HISTORY</p><h1>旧版课程与探索记录</h1><p>保留原课程、路线修订与 PPTX 版本；旧版路线实验不计作新学习包的独立后测。</p></div><div className="header-actions"><Link className="lp-button" to="/map">旧版学习地图</Link>{!window.go?.main?.App && <Link className="lp-button" to="/records">学习项目记录</Link>}</div></header>
    {error && <p className="error" role="alert">{error}</p>}
    {discoveries.length > 0 && <section className="discovery-history"><h2>探索记录</h2>{discoveries.map((session) => <Link key={session.id} to={`${window.go?.main?.App ? "/" : "/explore"}?session=${encodeURIComponent(session.id)}`}>
      <span><strong>{session.goal}</strong><small>{new Date(session.created_at).toLocaleString('zh-CN')}</small></span>
      <span>继续探索<ArrowRight size={16}/></span>
    </Link>)}</section>}
    <div className="history-layout"><aside>
      <label className="search"><Search size={16}/><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="搜索课程"/></label>
      {filtered.map((course) => <button key={course.id} className={selected === course.id ? 'active' : ''} onClick={() => setSelected(course.id)}><span>{course.title}</span><small>路线 v{course.plan_revision} · {course.status}</small></button>)}
    </aside><section>{active ? <div className="empty history-empty">
      <Clock3 size={30}/><h2>{active.title}</h2><p>{active.pages.filter((page) => page.completed).length} / {active.pages.filter((page) => page.route_state !== 'skipped').length} 页已完成，当前路线为 {active.mode}。</p>
      <div className="history-meta"><span><FileText size={15}/>{active.pages.length} 个学习页</span><span>路线修订 {active.plan_revision}</span><span>{active.pptx_path ? 'PPTX 可用' : 'PPTX 待生成'}</span></div>
      <Link className="primary" to={`/course/${active.id}`}>继续学习</Link>
    </div> : <div className="empty history-empty"><Clock3 size={30}/><h2>还没有课程</h2><p>完成一次前测后，个性化课程会出现在这里。</p></div>}</section></div>
  </div>;
}
