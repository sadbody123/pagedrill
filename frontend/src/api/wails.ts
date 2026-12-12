import { webApp, onWebJobEvent } from './http';
import type { AppError, BootstrapState, CompletePageResult, CourseRecord, DiagnosticSession, DiscoverySession, DiscoverySummary, DiscoveryProgress, JobEvent, JobRef, Library, PracticeResult, PracticeSession, ResponseResult, Settings, UpdateInfo } from './types';

interface GoApp {
  Bootstrap(): Promise<BootstrapState>;
  CreateLibrary(input: {name:string;description:string;language:string;cloud_processing_allowed:boolean}): Promise<Library>;
  SetLibraryCloudProcessing(id:string, allowed:boolean): Promise<Library>;
  ChooseSources(): Promise<string[]>;
  ChooseSourceFolder(): Promise<string>;
  ListDiscoveries(): Promise<DiscoverySummary[]>;
  ResumeDiscovery(id:string): Promise<DiscoveryProgress>;
  ImportSources(input: {library_id:string;paths:string[]}): Promise<{id:string;status:string}>;
  SyncCatalog(input:{manifest_url:string;public_key:string}): Promise<{id:string;status:string}>;
  StartDiscovery(input: {goal:string;library_id:string;language:string;duration_minutes:number}): Promise<DiscoverySession>;
  StartDiagnostic(sessionId:string,titleId:string): Promise<DiagnosticSession>;
  SubmitResponse(input:{diagnostic_id:string;item_id:string;response:unknown;duration_ms:number}): Promise<ResponseResult>;
  GenerateCourse(input:{session_id:string;diagnostic_id:string}): Promise<CourseRecord>;
  GetCourse(id:string): Promise<CourseRecord>;
  ListCourses(): Promise<CourseRecord[]>;
  CompletePage(courseId:string,pageId:string): Promise<CompletePageResult>;
  StartPractice(courseId:string,pageId:string): Promise<PracticeSession>;
  SubmitPractice(input:{practice_id:string;item_id:string;response:unknown;duration_ms:number}): Promise<PracticeResult>;
  ForceConcept(id:string,forced:boolean): Promise<void>;
  OpenDocument(id:string): Promise<void>;
  OpenCoursePPTX(id:string): Promise<void>;
  GetSettings(): Promise<Settings>;
  SaveSettings(input: Settings): Promise<void>;
  SaveAPIKey(value:string): Promise<void>;
  HasAPIKey(): Promise<boolean>;
  CheckForUpdates(): Promise<UpdateInfo>;
  OpenReleasePage(): Promise<void>;
  OpenSourcePage(): Promise<void>;
  CancelJob(id:string): Promise<void>;
  RetryJob(id:string): Promise<void>;
  ExportBackup(): Promise<string>;
  ImportBackup(): Promise<{pending_path:string;restart_required:boolean}>;
  Quit(): Promise<void>;
}

interface NativeGoApp extends GoApp {
  QueueDiscovery(input:{goal:string;library_id:string;language:string;duration_minutes:number}): Promise<JobRef>;
  QueueDiagnostic(input:{session_id:string;title_id:string}): Promise<JobRef>;
  QueueCourse(input:{session_id:string;diagnostic_id:string}): Promise<JobRef>;
  QueuePractice(input:{course_id:string;page_id:string}): Promise<JobRef>;
}

declare global {
  interface Window {
    go?: { main?: { App?: NativeGoApp } };
    runtime?: { EventsOn(name:string, callback:(payload:unknown)=>void): () => void };
  }
}

type TerminalJobEvent = 'job.completed'|'job.failed'|'job.cancelled';

function runQueued<T>(start:()=>Promise<JobRef>): Promise<T> {
  const events = window.runtime?.EventsOn;
  if (!events) return Promise.reject(new Error('Wails job events are unavailable'));
  return new Promise<T>((resolve,reject)=>{
    let jobID = '';
    let settled = false;
    const buffered: Array<[TerminalJobEvent,JobEvent]> = [];
    const disposers: Array<()=>void> = [];
    const cleanup = () => disposers.forEach((dispose)=>dispose());
    const finish = (name:TerminalJobEvent,event:JobEvent) => {
      if (!jobID) {
        buffered.push([name,event]);
        return;
      }
      if (settled || event.id !== jobID) return;
      settled = true;
      cleanup();
      if (name === 'job.completed') {
        resolve(event.result as T);
        return;
      }
      const detail: AppError = event.error ?? {code:name==='job.cancelled'?'JOB_CANCELLED':'JOB_FAILED',message:name==='job.cancelled'?'任务已取消':'后台任务失败',recoverable:true};
      reject(Object.assign(new Error(detail.message),detail));
    };
    (['job.completed','job.failed','job.cancelled'] as const).forEach((name)=>{
      disposers.push(events(name,(payload)=>finish(name,payload as JobEvent)));
    });
    void start().then((job)=>{
      jobID=job.id;
      buffered.splice(0).forEach(([name,event])=>finish(name,event));
    }).catch((error)=>{
      settled=true;
      cleanup();
      reject(error);
    });
  });
}

let nativeTarget: NativeGoApp | undefined;
let nativeProxy: GoApp | undefined;

export const desktop = (): GoApp => {
  const native = window.go?.main?.App;
  if (!native) return webApp as GoApp;
  if (nativeTarget === native && nativeProxy) return nativeProxy;
  nativeTarget = native;
  nativeProxy = new Proxy(native,{
    get(target,property,receiver){
      if(property==='StartDiscovery') return (input:Parameters<GoApp['StartDiscovery']>[0])=>runQueued<DiscoverySession>(()=>target.QueueDiscovery(input));
      if(property==='StartDiagnostic') return (sessionId:string,titleId:string)=>runQueued<DiagnosticSession>(()=>target.QueueDiagnostic({session_id:sessionId,title_id:titleId}));
      if(property==='GenerateCourse') return (input:Parameters<GoApp['GenerateCourse']>[0])=>runQueued<CourseRecord>(()=>target.QueueCourse(input));
      if(property==='StartPractice') return (courseId:string,pageId:string)=>runQueued<PracticeSession>(()=>target.QueuePractice({course_id:courseId,page_id:pageId}));
      const value=Reflect.get(target,property,receiver);
      return typeof value==='function'?value.bind(target):value;
    }
  });
  return nativeProxy;
};
export function onJobEvent(name:string, callback:(event:JobEvent)=>void){ return window.runtime?.EventsOn(name,(payload)=>callback(payload as JobEvent)) ?? onWebJobEvent(name,callback); }
export function onSourceDrop(callback:(paths:string[])=>void){ return window.runtime?.EventsOn('source.drop',(payload)=>callback(payload as string[])) ?? (()=>undefined); }
