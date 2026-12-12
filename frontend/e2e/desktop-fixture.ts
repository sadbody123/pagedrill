import type { Page } from '@playwright/test';

// Explicit, test-only Wails fixture. Production has no automatic fallback.
export async function installDesktopFixture(page:Page){
 await page.addInitScript(()=>{
  const concepts=[
   {id:'loss',name:'损失函数',description:'衡量预测与真实值之间的差异',prerequisites:[],probability:.94,evidence_count:3,state:'mastered',forced:false},
   {id:'gradient',name:'梯度',description:'函数在当前位置增长最快的方向',prerequisites:['loss'],probability:.72,evidence_count:2,state:'review',forced:false},
   {id:'learning-rate',name:'学习率',description:'控制每次参数更新的步长',prerequisites:['gradient'],probability:.43,evidence_count:1,state:'learn',forced:false},
   {id:'convergence',name:'收敛',description:'优化过程趋于稳定解',prerequisites:['gradient','learning-rate'],probability:.28,evidence_count:1,state:'learn',forced:false},
  ];
  const course={id:'demo-course',title:'梯度下降：核心概念与实践路径',status:'ready',plan_revision:1,mode:'partial',pptx_path:'',created_at:'2026-10-23',pages:[{id:'demo-page-1',order_index:0,title:'为什么沿负梯度前进',bullets:['梯度指出局部增长最快的方向','取负号意味着让损失下降','步长由学习率控制'],concept_ids:['gradient'],evidence_refs:[{document_id:'demo',content_unit_id:'unit-1',document_title:'机器学习讲义',heading:'梯度下降',locator:{page:12},excerpt:'梯度给出函数值局部增长最快方向。',body:'梯度给出函数值局部增长最快方向，因此参数更新使用负梯度。学习率控制每一次更新的步长。',excerpt_hash:'demo',score:1}],route_state:'selected',completed:false}]};
  const map={concepts,mastered_ratio:.25,mode:'partial',skipped_pages:6,estimated_minutes:28};
  const listeners=new Map<string,(event:unknown)=>void>();
  Object.assign(window,{runtime:{EventsOn(name:string,fn:(event:unknown)=>void){listeners.set(name,fn);return()=>listeners.delete(name)}},go:{main:{App:{
   async Bootstrap(){return {app_name:'PageDrill',version:'test',data_directory:'fixture',model_ready:true,model_label:'Test fixture',libraries:[{id:'library',name:'机器学习公开课',unit_count:38}],active_jobs:[],recent_jobs:[],migration:{status:'not_checked'},learning_map:map}},
   async ListDiscoveries(){return []},async GetCourse(){return course},async ListCourses(){return [course]},async ForceConcept(){},async OpenDocument(){},
   async QueueDiscovery(input:{goal:string}){setTimeout(()=>listeners.get('job.completed')?.({id:'fixture-job',result:{id:'session',goal:input.goal,library_id:'library',status:'titles_ready',created_at:'2026-10-23',concepts,titles:[{id:'1',title:input.goal+'：核心概念与实践路径',score:.91,reason:'覆盖先修关系'},{id:'2',title:'从直觉到应用：'+input.goal,score:.86,reason:'渐进学习'},{id:'3',title:input.goal+'的证据学习指南',score:.81,reason:'来源定位'}]}}),10);return {id:'fixture-job',status:'queued'}},
  }}}});
 });
}
