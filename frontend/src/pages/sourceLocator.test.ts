import { expect, it } from 'vitest';
import { sourceBody, sourceLocator, sourcePlace } from './sourceLocator';

it('shows the original page and full parsed body', () => {
  const evidence = {
    document_id: 'doc',
    content_unit_id: 'unit',
    document_title: '机器学习讲义',
    heading: '梯度下降',
    locator: { page: 12 },
    excerpt: '短摘录',
    body: '梯度下降通过负梯度更新参数。学习率控制步长。',
    excerpt_hash: 'hash',
    score: 1,
  };
  expect(sourceLocator(evidence)).toBe('机器学习讲义 · 第 12 页');
  expect(sourcePlace(evidence)).toBe('第 12 页');
  expect(sourceBody(evidence)).toContain('学习率控制步长');
});

it('uses slide numbers and falls back to the excerpt', () => {
  const evidence = {
    document_id: 'doc',
    content_unit_id: 'unit',
    document_title: '课堂 PPT',
    heading: '示意图',
    locator: { slide: 3 },
    excerpt: '  只有摘录  ',
    excerpt_hash: 'hash',
    score: 1,
  };
  expect(sourceLocator(evidence)).toBe('课堂 PPT · 第 3 张幻灯片');
  expect(sourceBody(evidence)).toBe('只有摘录');
});
