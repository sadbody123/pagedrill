import type { DiagnosticItem } from '../api/types';

export type AnswerValue = string | string[] | boolean | null;

export function hasAnswer(value: AnswerValue): boolean {
  if (value === null) return false;
  if (Array.isArray(value)) return value.length > 0;
  return typeof value === 'boolean' || value.trim().length > 0;
}

interface Props {
  item: DiagnosticItem;
  value: AnswerValue;
  onChange: (value: AnswerValue) => void;
  disabled?: boolean;
  compact?: boolean;
}

export function AssessmentAnswer({ item, value, onChange, disabled = false, compact = false }: Props) {
  const className = compact ? 'practice-options' : 'answer-options';
  if (item.item_type === 'single_choice' || item.item_type === 'multiple_choice') {
    return <div className={className} aria-label={item.item_type === 'multiple_choice' ? '多选答案' : '单选答案'}>
      {item.item_type === 'multiple_choice' && <small className="answer-hint">可选择多个答案</small>}
      {item.options?.map((option, index) => {
        const letter = String.fromCharCode(65 + index);
        const selected = Array.isArray(value) ? value.includes(letter) : value === letter;
        return <button type="button" key={`${letter}-${option}`} disabled={disabled} aria-pressed={selected} className={selected ? 'selected' : ''} onClick={() => {
          if (item.item_type === 'single_choice') { onChange(letter); return; }
          const current = Array.isArray(value) ? value : [];
          onChange(selected ? current.filter((entry) => entry !== letter) : [...current, letter].sort());
        }}><code>{letter}</code><span>{option}</span></button>;
      })}
    </div>;
  }
  if (item.item_type === 'true_false') {
    return <div className={className} aria-label="判断答案">{([true, false] as const).map((choice) =>
      <button type="button" key={String(choice)} disabled={disabled} aria-pressed={value === choice} className={value === choice ? 'selected' : ''} onClick={() => onChange(choice)}><span>{choice ? '正确' : '错误'}</span></button>,
    )}</div>;
  }
  if (item.item_type === 'numeric') {
    return <label className="answer-entry"><span>数值答案</span><input type="number" step="any" disabled={disabled} value={typeof value === 'string' ? value : ''} onChange={(event) => onChange(event.target.value)} /></label>;
  }
  if (item.item_type === 'short_answer') {
    return <label className="answer-entry"><span>简答</span><textarea rows={compact ? 3 : 4} disabled={disabled} value={typeof value === 'string' ? value : ''} onChange={(event) => onChange(event.target.value)} /></label>;
  }
  return <p role="alert">当前题型无法作答，请重新生成题目。</p>;
}
