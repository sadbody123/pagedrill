import type { EvidenceRef } from '../api/types';

export function sourceLocator(evidence?: EvidenceRef) {
  if (!evidence) return '证据定位不可用';
  const page = locatorNumber(evidence.locator.page);
  const slide = locatorNumber(evidence.locator.slide);
  const section = locatorNumber(evidence.locator.section);
  const place = page ? `第 ${page} 页` : slide ? `第 ${slide} 张幻灯片` : section ? `第 ${section} 节` : '';
  const title = evidence.document_title || '原始资料';
  return place ? `${title} · ${place}` : title;
}

export function sourcePlace(evidence?: EvidenceRef) {
  const label = sourceLocator(evidence);
  const separator = label.lastIndexOf(' · ');
  return separator >= 0 ? label.slice(separator + 3) : '';
}

export function sourceBody(evidence?: EvidenceRef) {
  const body = evidence?.body?.trim();
  if (body) return body;
  const excerpt = evidence?.excerpt?.trim();
  return excerpt || '该页缺少可展示正文。';
}

function locatorNumber(value: unknown) {
  if (typeof value === 'number' && Number.isFinite(value)) return String(value);
  if (typeof value === 'string' && value.trim()) return value.trim();
  return '';
}
