// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { DiagnosticItem } from '../api/types';
import { AssessmentAnswer, hasAnswer } from './AssessmentAnswer';

function item(item_type: DiagnosticItem['item_type']): DiagnosticItem {
  return { id: 'item', item_type, stem: '题目', options: ['第一项', '第二项', '第三项'], concept_ids: [], difficulty: .5, evidence_refs: [] };
}

describe('assessment answer', () => {
  it('submits one letter for single choice and an array for multiple choice', () => {
    const change = vi.fn();
    const view = render(<AssessmentAnswer item={item('single_choice')} value={null} onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: /B.*第二项/ }));
    expect(change).toHaveBeenCalledWith('B');
    view.rerender(<AssessmentAnswer item={item('multiple_choice')} value={['A']} onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: /C.*第三项/ }));
    expect(change).toHaveBeenLastCalledWith(['A', 'C']);
    view.rerender(<AssessmentAnswer item={item('multiple_choice')} value={['A', 'C']} onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: /A.*第一项/ }));
    expect(change).toHaveBeenLastCalledWith(['C']);
  });

  it('keeps false as a valid answer for true/false items', () => {
    const change = vi.fn();
    render(<AssessmentAnswer item={item('true_false')} value={false} onChange={change} />);
    expect(screen.getByRole('button', { name: '错误' }).getAttribute('aria-pressed')).toBe('true');
    expect(hasAnswer(false)).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '正确' }));
    expect(change).toHaveBeenCalledWith(true);
  });

  it('supports numeric and short-answer entry without inventing choice letters', () => {
    const change = vi.fn();
    const view = render(<AssessmentAnswer item={item('numeric')} value={null} onChange={change} />);
    fireEvent.change(screen.getByRole('spinbutton', { name: '数值答案' }), { target: { value: '0.25' } });
    expect(change).toHaveBeenCalledWith('0.25');
    view.rerender(<AssessmentAnswer item={item('short_answer')} value={null} onChange={change} />);
    fireEvent.change(screen.getByRole('textbox', { name: '简答' }), { target: { value: '负梯度' } });
    expect(change).toHaveBeenLastCalledWith('负梯度');
    expect(hasAnswer('  ')).toBe(false);
    expect(hasAnswer([])).toBe(false);
    expect(hasAnswer(null)).toBe(false);
  });
});
