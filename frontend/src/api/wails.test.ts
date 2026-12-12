// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { desktop, onJobEvent } from './wails';

describe('Wails desktop bridge', () => {
  afterEach(() => {
    delete window.go;
    delete window.runtime;
    vi.unstubAllGlobals();
  });

  it('uses the typed native App binding when present', async () => {
    const bootstrap = vi.fn().mockResolvedValue({ app_name: 'native' });
    window.go = { main: { App: { Bootstrap: bootstrap } as never } };
    await desktop().Bootstrap();
    expect(bootstrap).toHaveBeenCalledOnce();
  });

  it('reports a missing HTTP backend instead of simulating success', async () => {
    const fetch = vi.fn().mockRejectedValue(new Error('offline'));
    vi.stubGlobal('fetch', fetch);
    await expect(desktop().Bootstrap()).rejects.toThrow('offline');
    expect(fetch).toHaveBeenCalled();
  });

  it('subscribes to native job events and returns the disposer', () => {
    const dispose = vi.fn();
    const eventsOn = vi.fn().mockReturnValue(dispose);
    window.runtime = { EventsOn: eventsOn };
    const returned = onJobEvent('job.progress', vi.fn());
    expect(eventsOn).toHaveBeenCalledWith('job.progress', expect.any(Function));
    expect(returned).toBe(dispose);
  });

  it('resolves long native workflows from persisted job events', async () => {
    const listeners = new Map<string,(payload:unknown)=>void>();
    window.runtime = { EventsOn: vi.fn((name:string,callback:(payload:unknown)=>void)=>{listeners.set(name,callback);return vi.fn()}) };
    const QueueDiscovery = vi.fn().mockResolvedValue({id:'job-1',status:'queued'});
    window.go = {main:{App:{QueueDiscovery} as never}};
    const pending = desktop().StartDiscovery({goal:'梯度',library_id:'library',language:'zh',duration_minutes:45});
    await Promise.resolve();
    listeners.get('job.completed')?.({id:'job-1',result:{id:'job-1',goal:'梯度',library_id:'library',status:'titles_ready',titles:[],concepts:[],created_at:'2026-08-20T00:00:00Z'}});
    await expect(pending).resolves.toMatchObject({id:'job-1',status:'titles_ready'});
    expect(QueueDiscovery).toHaveBeenCalledWith({goal:'梯度',library_id:'library',language:'zh',duration_minutes:45});
  });
});
