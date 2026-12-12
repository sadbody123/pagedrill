import { Check, List, Map as MapIcon, RotateCcw } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import type { Concept } from '../api/types';
import { desktop } from '../api/wails';
import { useAppStore } from '../store/appStore';
import '../styles/legacy-ui.css';

function conceptLayout(concepts: Concept[]) {
  const byID = new Map(concepts.map((concept) => [concept.id, concept]));
  const depths = new Map<string, number>();
  function depth(id: string, visiting = new Set<string>()): number {
    if (depths.has(id)) return depths.get(id) || 0;
    if (visiting.has(id)) return 0;
    const concept = byID.get(id);
    if (!concept) return 0;
    const nextVisiting = new Set(visiting).add(id);
    const value = concept.prerequisites.length
      ? Math.max(0, ...concept.prerequisites.map((prerequisite) => depth(prerequisite, nextVisiting) + 1))
      : 0;
    depths.set(id, value);
    return value;
  }
  concepts.forEach((concept) => depth(concept.id));
  const maximumDepth = Math.max(0, ...depths.values());
  const groups = Array.from({ length: maximumDepth + 1 }, () => [] as Concept[]);
  concepts.forEach((concept) => groups[depths.get(concept.id) || 0].push(concept));
  const maximumRows = Math.max(1, ...groups.map((group) => group.length));
  const width = Math.max(1000, (maximumDepth + 1) * 280);
  const height = Math.max(520, maximumRows * 282 + 60);
  const positions = new Map<string, { x: number; y: number }>();
  groups.forEach((group, level) => {
    const x = maximumDepth === 0 ? (width - 230) / 2 : 35 + (level * (width - 300)) / maximumDepth;
    const startY = (height - (group.length - 1) * 282 - 250) / 2;
    group.forEach((concept, row) => positions.set(concept.id, { x, y: startY + row * 282 }));
  });
  const edges = concepts.flatMap((concept) => concept.prerequisites
    .filter((id) => positions.has(id))
    .map((id) => ({ from: positions.get(id)!, to: positions.get(concept.id)! })));
  return { positions, edges, height, width };
}

export function LearningMapPage() {
  const map = useAppStore((state) => state.bootstrap?.learning_map);
  const refresh = useAppStore((state) => state.refresh);
  const [view, setView] = useState<'map' | 'list'>('map');
  const [saving, setSaving] = useState('');
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const loading = useAppStore(state => state.loading);
  const concepts = map?.concepts || [];
  const names = new Map(concepts.map((concept) => [concept.id, concept.name]));
  const layout = useMemo(() => conceptLayout(concepts), [concepts]);

  async function includeConcept(id: string) {
    if (saving) return;
    setSaving(id);
    setNotice(''); setError('');
    try {
      await desktop().ForceConcept(id, true);
      await refresh();
      setNotice('概念已加入路线；若正在阅读学习页，后续路线将在完成当前页后更新。');
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '路线更新失败，请重试。');
    } finally {
      setSaving('');
    }
  }

  return (
    <div className="page map-page legacy-map-page">
      <Link className="legacy-back-link" to={window.go?.main?.App?'/history':'/records'}>← 返回学习记录</Link>
      <header className="page-header compact">
        <div>
          <p className="eyebrow">旧版课程 · 学习地图</p>
          <h1>学习地图</h1>
          <p>历史 BKT 实验记录，未经真实用户校准，不代表新学习包的验证结果。可主动恢复旧路线中的任何概念。</p>
        </div>
        <div className="segmented">
          <button aria-pressed={view==='map'} className={view === 'map' ? 'active' : ''} onClick={() => setView('map')} title="概念图">
            <MapIcon size={17} /><span>地图</span>
          </button>
          <button aria-pressed={view==='list'} className={view === 'list' ? 'active' : ''} onClick={() => setView('list')} title="列表">
            <List size={17} /><span>列表</span>
          </button>
        </div>
      </header>
      {notice && <div className="inline-notice" role="status">{notice}</div>}
      {error && <p className="error" role="alert">{error}</p>}
      {loading&&!map&&<p role="status">正在读取历史概念记录…</p>}
      {!loading&&concepts.length===0&&<div className="legacy-map-empty"><h2>还没有旧版概念记录</h2><p>新 SQL 学习包的验证结果在学习记录中查看。使用自己的资料生成课程后，相关旧版概念会显示在这里。</p><Link to="/explore">使用自己的资料</Link></div>}
      <section className="map-summary">
        <div><strong>实验</strong><span>旧版规则</span></div>
        <div><strong>{map?.estimated_minutes || 0}</strong><span>历史估算分钟</span></div>
        <div><strong>{map?.skipped_pages || 0}</strong><span>历史跳过页数</span></div>
        <p><span>历史规则：</span><i className="mastered" />掌握 <i className="review" />复习 <i className="learn" />薄弱</p>
      </section>
      {view === 'map' ? (
        <div className="concept-viewport">
        <div className="concept-canvas" aria-label="概念先修关系图" style={{ height: layout.height, width: layout.width, minWidth: '100%' }}>
          <svg className="concept-lines" viewBox={`0 0 ${layout.width} ${layout.height}`} preserveAspectRatio="none" aria-hidden="true">
            <defs>
              <marker id="concept-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="5" markerHeight="5" orient="auto-start-reverse">
                <path d="M 0 0 L 8 4 L 0 8 z" />
              </marker>
            </defs>
            {layout.edges.map((edge, index) => (
              <path
                key={index}
                d={`M ${edge.from.x + 230} ${edge.from.y + 125} C ${edge.from.x + 270} ${edge.from.y + 125}, ${edge.to.x - 40} ${edge.to.y + 125}, ${edge.to.x} ${edge.to.y + 125}`}
                markerEnd="url(#concept-arrow)"
              />
            ))}
          </svg>
          {concepts.map((concept, index) => (
            <article
              key={concept.id}
              className={`concept-node ${concept.state}`}
              style={{ left: layout.positions.get(concept.id)?.x || 0, top: layout.positions.get(concept.id)?.y || 0 }}
            >
              <span className="node-index">{String(index + 1).padStart(2, '0')}</span>
              <h2>{concept.name}</h2>
              <p>{concept.description}</p>
              {concept.prerequisites.length > 0 && (
                <small className="prerequisite-label">
                  先修：{concept.prerequisites.map((id) => names.get(id) || id).join('、')}
                </small>
              )}
              <footer>
                <span>待复查</span>
                <small>{concept.evidence_count} 条证据</small>
                <button title="加入学习路线" aria-label={concept.forced?`${concept.name}已加入路线`:`将${concept.name}加入学习路线`} disabled={Boolean(saving)||concept.forced} onClick={() => includeConcept(concept.id)}>{concept.forced?<Check size={15}/>:<RotateCcw size={15}/>}<span>{concept.forced?'已加入':saving===concept.id?'正在加入…':'加入路线'}</span></button>
              </footer>
            </article>
          ))}
        </div>
        </div>
      ) : (
        <div className="legacy-concept-table">
          <table><caption>旧版概念与路线操作</caption><thead><tr><th scope="col">概念</th><th scope="col">说明</th><th scope="col">历史状态</th><th scope="col">路线操作</th></tr></thead><tbody>{concepts.map(concept=><tr key={concept.id}><th scope="row"><span className={`state-dot ${concept.state}`} aria-hidden="true"/>{concept.name}</th><td>{concept.description}</td><td>待复查</td><td><button aria-label={concept.forced?`${concept.name}已加入路线`:`将${concept.name}加入学习路线`} disabled={Boolean(saving)||concept.forced} onClick={()=>includeConcept(concept.id)}>{concept.forced?'已加入':saving===concept.id?'正在加入…':'加入路线'}</button></td></tr>)}</tbody></table>
        </div>
      )}
    </div>
  );
}
