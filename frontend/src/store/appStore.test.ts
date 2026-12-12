import { describe, expect, it } from 'vitest';
import { jobStatusFromEvent } from './appStore';

describe('jobStatusFromEvent', () => {
  it('keeps progress events active', () => {
    expect(jobStatusFromEvent('job.progress')).toBe('running');
  });

  it('preserves a reported blocked state on the failure event', () => {
    expect(jobStatusFromEvent('job.failed', 'blocked')).toBe('blocked');
  });

  it.each([
    ['job.completed', 'completed'],
    ['job.failed', 'failed'],
    ['job.cancelled', 'cancelled'],
  ] as const)('maps %s to %s', (event, status) => {
    expect(jobStatusFromEvent(event)).toBe(status);
  });
});
