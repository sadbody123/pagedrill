import { rpc, type learningpackAssessment as Assessment, type learningpackPackage as Pack, type learningpackProgress as Progress, type learningpackResponse as Response, type learningpackSummary as Summary } from '../../api/generated';

export type { Assessment, Pack, Progress, Response, Summary };
export const phases = [
  { id: 'pretest', label: '前测', condition: '先尝试，了解起点' },
  { id: 'practice', label: '补缺练习', condition: '完成前测后开启' },
  { id: 'posttest', label: '独立后测', condition: '完成练习后开启' },
  { id: 'review_7d', label: '七天复测', condition: '后测完成七天后' },
] as const;
export const phaseName = (id: string) => phases.find(p => p.id === id)?.label ?? id;
export const statusNames: Record<string, string> = { untested: '尚未测评', needs_practice: '需练习', pretest_passed: '前测独立通过', practice_passed: '练习独立通过', posttest_passed: '后测独立通过', review_passed: '复测独立通过', practice_assisted: '练习辅助后通过', posttest_assisted: '后测辅助后通过', review_assisted: '复测辅助后通过' };
export const completed = (progress: Progress | undefined | null, phase: string) => Boolean(progress?.assessments?.some(a => a.phase === phase && a.status === 'completed'));
export function responseLabel(response: Response) {
  if (response.status !== 'verified') return '待验证';
  return response.correct ? response.hint_used ? '辅助后通过' : '独立通过' : '需练习';
}
export const independentCount = (assessment: Assessment) => assessment.responses?.filter(r => r.correct && !r.hint_used && r.status === 'verified').length ?? 0;
export function dateLabel(value: string) {
  const date = new Date(value);
  return Number.isFinite(date.getTime()) ? new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' }).format(date) : '时间待确认';
}
export function suggestedPhase(progress: Progress | undefined, due: boolean) {
  const active = progress?.assessments?.find(a => a.status === 'active');
  if (active) return active.phase;
  if (!completed(progress, 'pretest')) return 'pretest';
  if (!completed(progress, 'practice')) return 'practice';
  if (!completed(progress, 'posttest')) return 'posttest';
  return due ? 'review_7d' : '';
}
export function phaseAvailable(progress: Progress | null, phase: string, due: boolean) {
  return phase === 'pretest' || Boolean(progress?.assessments?.some(a => a.phase === phase)) || (phase === 'practice' && completed(progress, 'pretest')) || (phase === 'posttest' && completed(progress, 'practice')) || (phase === 'review_7d' && due);
}

export async function loadCatalog() {
  const [items, reviews] = await Promise.all([rpc('ListPackages'), rpc('DueReviews')]);
  const packs = items ?? []; const progress: Record<string, Progress> = {}; const failures: string[] = [];
  // Bound concurrency for libraries containing many user-imported packages.
  for (let offset = 0; offset < packs.length; offset += 4) {
    const chunk = packs.slice(offset, offset + 4);
    const results = await Promise.allSettled(chunk.map(pack => rpc('PackageProgress', pack.hash)));
    results.forEach((result, index) => { if (result.status === 'fulfilled') progress[chunk[index].hash] = result.value; else failures.push(chunk[index].title); });
  }
  return { packs, progress, reviews: reviews ?? [], failures };
}
