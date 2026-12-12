import { Database } from 'lucide-react';
import type { learningpackQuestion as Question } from '../../api/generated';

export function ExampleData({ question, full = false, onExpand }: { question: Question; full?: boolean; onExpand?: () => void }) {
  if (!question.example?.tables?.length) return <p className="lp-muted">本题没有示例数据表。</p>;
  return <div className="lp-example-data">{question.example.tables.map(table => <section key={table.name}><header><span><Database size={16}/>{table.name}</span><small>示例数据 · {table.rows?.length ?? 0} 行</small></header><div className="lp-table-scroll" role="region" tabIndex={0} aria-label={`${table.name} 示例数据`}><table><thead><tr>{table.columns?.map(column => <th key={column.name} scope="col">{column.name}<small>{column.type}</small></th>)}</tr></thead><tbody>{(full ? table.rows : table.rows?.slice(0, 3))?.map((row, i) => <tr key={i}>{row?.map((value, j) => <td key={j}>{value === null ? <span className="lp-null">NULL</span> : String(value)}</td>)}</tr>)}</tbody></table></div>{!full && onExpand && <footer><small>当前展示 {Math.min(3, table.rows?.length ?? 0)} 行</small><button onClick={event => { event.currentTarget.focus({ preventScroll: true }); onExpand(); }}>查看全部数据 →</button></footer>}</section>)}</div>;
}
