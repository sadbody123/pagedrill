import { rpc, request, sessionToken, type Operations } from './generated';
import type { JobEvent } from './types';

export async function download(path:string, name:string) {
  const response=await request(path);const url=URL.createObjectURL(await response.blob());
  const link=document.createElement('a');link.href=url;link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(url),1000);
}

async function queued(name:'QueueDiscovery'|'QueueDiagnostic'|'QueueCourse'|'QueuePractice',input:unknown) {
  const job=await rpc(name,input as never);
  for (;;) {
    const response=await request('/api/jobs/'+encodeURIComponent(job.id));
    const state=await response.json() as {status:string;result:unknown;error?:{message?:string}};
    if(state.status==='completed')return state.result;
    if(['failed','cancelled','blocked'].includes(state.status))throw new Error(state.error?.message || '任务已停止，可在资料库中重试');
    await new Promise(resolve=>setTimeout(resolve,750));
  }
}

function chooseFiles(folder=false):Promise<string[]> {
  return new Promise((resolve,reject)=>{
    const input=document.createElement('input');input.type='file';input.multiple=true;input.accept='.pdf,.pptx,.docx,.md,.markdown,.txt';
    if(folder)input.setAttribute('webkitdirectory','');
    input.oncancel=()=>resolve([]);
    input.onchange=()=>{const data=new FormData();for(const file of input.files??[])data.append('files',file);if(!input.files?.length){resolve([]);return};void request('/api/upload',{method:'POST',body:data}).then(r=>r.json()).then(resolve,reject)};
    input.click();
  });
}
const folders=new Map<string,string[]>();
const unsupported=async()=>{throw new Error('此操作请使用本地 CLI：运行 --help 查看备份与恢复命令。')};
const custom:Record<string,(...args:never[])=>unknown>={
  ChooseSources:()=>chooseFiles(),
  ChooseSourceFolder:async()=>{const files=await chooseFiles(true);if(!files.length)return '';const id=crypto.randomUUID();folders.set(id,files);return id},
  ImportSources:async(input:{library_id:string;paths:string[]})=>{const result=await rpc('ImportSources',{...input,paths:input.paths.flatMap(id=>folders.get(id)??[id])});input.paths.forEach(id=>folders.delete(id));return result},
  StartDiscovery:(input:unknown)=>queued('QueueDiscovery',input),
  StartDiagnostic:(session_id:string,title_id:string)=>queued('QueueDiagnostic',{session_id,title_id}),
  GenerateCourse:(input:unknown)=>queued('QueueCourse',input),
  StartPractice:(course_id:string,page_id:string)=>queued('QueuePractice',{course_id,page_id}),
  OpenDocument:(id:string)=>download('/api/documents/'+encodeURIComponent(id),'source'),
  OpenCoursePPTX:(id:string)=>download('/api/pptx/'+encodeURIComponent(id),'course.pptx'),
  OpenSourcePage:async()=>{window.open('https://github.com/sadbody123/pagedrill','_blank','noopener,noreferrer')},
  OpenReleasePage:async()=>{window.open('https://github.com/sadbody123/pagedrill/releases','_blank','noopener,noreferrer')},
  ExportBackup:unsupported,ImportBackup:unsupported,
  Quit:async()=>{throw new Error('关闭浏览器标签即可；在启动终端按 Ctrl+C 停止服务。')},
};
// Legacy screens keep their Wails-shaped adapter. New screens call the generated
// contract directly; all computation and persistence live in the Go core.
export const webApp=new Proxy({}, {get:(_,name:string)=>custom[name]??((...args:never[])=>rpc(name as keyof Operations,...args as Operations[keyof Operations]['args']))});

let events:EventSource|undefined;
const listeners=new Map<string,Set<(event:JobEvent)=>void>>();
export function onWebJobEvent(name:string,callback:(event:JobEvent)=>void) {
  let group=listeners.get(name);if(!group){group=new Set();listeners.set(name,group)}group.add(callback);
  void sessionToken().then(()=>{
    if(events || !listeners.size)return;
    events=new EventSource('/api/events');
    for(const eventName of ['job.progress','job.completed','job.failed','job.cancelled'])events.addEventListener(eventName,event=>{
      const value=JSON.parse((event as MessageEvent).data) as JobEvent;listeners.get(eventName)?.forEach(fn=>fn(value));
    });
  }).catch(()=>{/* The bootstrap renders the connection error. */});
  return()=>{group.delete(callback);if(!group.size)listeners.delete(name);if(!listeners.size){events?.close();events=undefined}};
}
