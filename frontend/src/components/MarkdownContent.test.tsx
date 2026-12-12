// @vitest-environment jsdom
import { cleanup, render } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { MarkdownContent } from './MarkdownContent';
afterEach(cleanup);
it('renders real learning structure while escaping source HTML and unsafe links', () => {
  const { container } = render(<MarkdownContent content={'# NULL\n\nUse **IS NULL** and `COUNT(*)`.\n\n- first\n- second\n\n```sql\nSELECT 1;\n```\n\n<script>alert(1)</script>\n\n[unsafe](javascript:alert) and [source](https://sqlite.org)'}/>);
  expect(container.querySelector('h2')?.textContent).toBe('NULL');
  expect(container.querySelectorAll('li')).toHaveLength(2);
  expect(container.querySelector('pre')?.textContent).toBe('SELECT 1;');
  expect(container.querySelector('script')).toBeNull();
  expect(container.querySelectorAll('a')).toHaveLength(1);
  expect(container.querySelector('a')?.getAttribute('href')).toBe('https://sqlite.org');
});
