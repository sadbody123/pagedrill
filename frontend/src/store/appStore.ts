import { create } from 'zustand';
import { desktop } from '../api/wails';
import type { BootstrapState, Job } from '../api/types';

export type JobEventName = 'job.progress'|'job.completed'|'job.failed'|'job.cancelled';

export function jobStatusFromEvent(name: JobEventName, reported?: Job['status']): Job['status'] {
  return reported ?? (name === 'job.progress' ? 'running' : name.slice(4) as Job['status']);
}

interface AppStore { bootstrap:BootstrapState|null; loading:boolean; error:string; jobs:Job[]; refresh:()=>Promise<void>; upsertJob:(job:Partial<Job>&{id:string})=>void }
export const useAppStore=create<AppStore>((set,get)=>({
  bootstrap:null,loading:true,error:"",jobs:[],
  refresh:async()=>{set({loading:true,error:""});try{const bootstrap=await desktop().Bootstrap();set({bootstrap,jobs:bootstrap.recent_jobs,loading:false})}catch(reason){set({loading:false,error:reason instanceof Error?reason.message:String(reason)})}},
  upsertJob:(update)=>{const jobs=[...get().jobs];const index=jobs.findIndex((job)=>job.id===update.id);if(index>=0)jobs[index]={...jobs[index],...update};else jobs.push({kind:'task',status:'running',stage:'starting',progress:0,...update});set({jobs})},
}));
