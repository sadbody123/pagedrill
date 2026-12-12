import { ArrowRight, BookOpen, Check, Clock3, FileUp, FolderOpen, Sparkles } from 'lucide-react';
import { FormEvent, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { desktop } from '../api/wails';
import type { DiagnosticSession, DiscoverySession } from '../api/types';
import { AssessmentAnswer, hasAnswer, type AnswerValue } from '../components/AssessmentAnswer';
import { useLocalDraft } from '../hooks/useLocalDraft';
import { useAppStore } from '../store/appStore';
import '../styles/legacy-ui.css';

function storedAnswer(raw:string):AnswerValue {
  try { const value:unknown=JSON.parse(raw); return typeof value==='string'||typeof value==='boolean'||(Array.isArray(value)&&value.every(entry=>typeof entry==='string')) ? value as AnswerValue : null; }
  catch { return null; }
}

interface PageScope { active:boolean; route:string }

export function HomePage(){
  const navigate=useNavigate();
  const location=useLocation();
  const [searchParams,setSearchParams]=useSearchParams();
  const resumeID=searchParams.get('session')||'';
  const {bootstrap,jobs}=useAppStore(); const libraries=bootstrap?.libraries||[];
  const goalDraft=useLocalDraft('legacy-discovery-goal','理解梯度下降为什么有效，并能判断学习率是否合适');
  const goal=goalDraft.value; const setGoal=goalDraft.setValue;
  const [libraryId,setLibraryId]=useState(searchParams.get('library')||'');const [duration,setDuration]=useState(45);const [session,setSession]=useState<DiscoverySession|null>(null);const [selected,setSelected]=useState('');const [diagnostic,setDiagnostic]=useState<DiagnosticSession|null>(null);const [working,setWorking]=useState(false);const [loading,setLoading]=useState(false);const [error,setError]=useState('');
  const [restoredLocation,setRestoredLocation]=useState('');
  const pageScope=useRef<PageScope>({active:false,route:''});
  const [operation,setOperation]=useState<'resume'|'discovery'|'diagnostic'|'response'|'course'>('resume');
  const activeLibrary=libraries.some(library=>library.id===libraryId)?libraryId:libraries[0]?.id||'';
  const busy=working||loading||Boolean(resumeID&&restoredLocation!==location.key);
  const item=diagnostic?.items.find((candidate)=>candidate.id===diagnostic.pending_item_ids[0]);
  const answerDraft=useLocalDraft(`legacy-diagnostic:${diagnostic?.id||'none'}:${item?.id||'none'}`);
  const answer=storedAnswer(answerDraft.value);
  const setAnswer=(value:AnswerValue)=>answerDraft.setValue(JSON.stringify(value));
  const library=libraries.find(candidate=>candidate.id===activeLibrary);
  const modelMissing=bootstrap?.model_ready===false;
  const kind=operation==='discovery'?'start_discovery':operation==='diagnostic'?'start_diagnostic':operation==='course'?'generate_course':'';
  const currentJob=jobs.find(job=>job.kind===kind&&(job.status==='running'||job.status==='queued'));
  function isCurrent(scope:PageScope){
    // BrowserRouter updates the URL before a concurrent navigation commits.
    // Respect that user navigation even if a model reply arrives in that gap.
    return scope.active&&pageScope.current===scope&&scope.route===window.location.pathname+window.location.search+window.location.hash;
  }
  useLayoutEffect(()=>{
    const scope:PageScope={active:true,route:location.pathname+location.search+location.hash};pageScope.current=scope;
    // Invalidate UI effects, not the backend job. Returning later restores its result.
    return ()=>{scope.active=false};
  },[location.key]);
  useEffect(()=>{
    const scope=pageScope.current;
    setWorking(false);
    if(!resumeID){setLoading(false);setSession(null);setSelected('');setDiagnostic(null);setLibraryId(searchParams.get('library')||'');return}
    setLoading(true);setError('');setOperation('resume');setSession(null);setDiagnostic(null);
    void desktop().ResumeDiscovery(resumeID).then((progress)=>{
      if(!isCurrent(scope))return;
      if(progress.course_id){navigate(`/course/${progress.course_id}`,{replace:true});return}
      setGoal(progress.session.goal);setLibraryId(progress.session.library_id);setDuration(progress.duration_minutes);
      setSession(progress.session);setSelected(progress.selected_title_id);setDiagnostic(progress.diagnostic||null);
    }).catch((reason)=>{if(isCurrent(scope))setError(reason instanceof Error?reason.message:'无法恢复探索')}).finally(()=>{if(isCurrent(scope)){setLoading(false);setRestoredLocation(location.key)}});
  },[resumeID,location.key,navigate,setGoal]);
  async function generateCourse(current:DiagnosticSession,scope:PageScope){
    if(!isCurrent(scope))return;
    setOperation('course');
    const course=await desktop().GenerateCourse({session_id:current.session_id,diagnostic_id:current.id});
    if(isCurrent(scope))navigate(`/course/${course.id}`);
  }
  async function submit(event:FormEvent){
    event.preventDefault();if(busy||!goal.trim()||!activeLibrary||modelMissing)return;
    const scope=pageScope.current;
    setWorking(true);setError('');setOperation('discovery');
    // The URL owns restoration; do not race ResumeDiscovery with a second local snapshot.
    try{const created=await desktop().StartDiscovery({goal:goal.trim(),library_id:activeLibrary,language:'zh',duration_minutes:duration});if(isCurrent(scope))setSearchParams({session:created.id})}
    catch(reason){if(isCurrent(scope))setError(reason instanceof Error?reason.message:'无法开始探索')}
    finally{if(isCurrent(scope))setWorking(false)}
  }
  async function beginDiagnostic(){
    if(busy||!session||!selected)return;
    const scope=pageScope.current;
    setWorking(true);setError('');setOperation('diagnostic');
    try{const current=await desktop().StartDiagnostic(session.id,selected);if(isCurrent(scope))setDiagnostic(current)}
    catch(reason){if(isCurrent(scope))setError(reason instanceof Error?reason.message:'无法生成前测')}
    finally{if(isCurrent(scope))setWorking(false)}
  }
  async function submitAnswer(){
    if(busy||!diagnostic||!item||!hasAnswer(answer))return;
    const scope=pageScope.current;
    setWorking(true);setError('');setOperation('response');
    try{
      const saved=await desktop().ResumeDiscovery(diagnostic.session_id);
      if(!isCurrent(scope))return;
      if(saved.diagnostic&&!saved.diagnostic.pending_item_ids.includes(item.id)){
        setDiagnostic(saved.diagnostic);answerDraft.clear();
        if(saved.diagnostic.status==='completed')await generateCourse(saved.diagnostic,scope);
        return;
      }
      const result=await desktop().SubmitResponse({diagnostic_id:diagnostic.id,item_id:item.id,response:answer,duration_ms:0});
      if(!isCurrent(scope))return;
      answerDraft.clear();
      if(result.diagnostic_complete){
        const completed={...diagnostic,status:'completed',answered_item_ids:Array.from(new Set([...diagnostic.answered_item_ids,item.id])),pending_item_ids:[]};
        setDiagnostic(completed);await generateCourse(completed,scope);
      }else{
        const progress=await desktop().ResumeDiscovery(diagnostic.session_id);
        if(isCurrent(scope))setDiagnostic(progress.diagnostic||null);
      }
    }catch(reason){if(isCurrent(scope))setError(reason instanceof Error?reason.message:'无法提交答案')}
    finally{if(isCurrent(scope))setWorking(false)}
  }
  async function retryCourse(){
    if(busy||!diagnostic)return;
    const scope=pageScope.current;
    setWorking(true);setError('');
    try{await generateCourse(diagnostic,scope)}catch(reason){if(isCurrent(scope))setError(reason instanceof Error?reason.message:'无法生成课程')}finally{if(isCurrent(scope))setWorking(false)}
  }
  const titleState=session?'done':busy&&operation==='discovery'?'active':error&&operation==='discovery'?'failed':'';
  const diagnosticState=diagnostic?.status==='completed'?'done':diagnostic||busy&&operation==='diagnostic'?'active':error&&operation==='diagnostic'?'failed':'';
  return <div className="page explore legacy-explore">
    <header className="page-header"><div><p className="eyebrow">EXPLORE · LOCAL FIRST</p><h1>今天想弄懂什么？</h1><p>从自己的资料生成有来源的学习草稿。题目与路线待审核，学习结果请通过独立任务验证。</p></div><div className="model-status"><span className={bootstrap?.model_ready?'online':'offline'}/><div><small>当前模型</small><strong>{bootstrap?.model_label||'未配置模型'}</strong></div><Link to="/settings">配置</Link></div></header>
    <section className="explore-workbench">
      <form onSubmit={submit} className="goal-form">
        <label><span>学习目标</span><textarea value={goal} disabled={busy} onChange={(event)=>setGoal(event.target.value)} rows={4}/></label>
        <div className="form-grid"><label><span>资料范围</span><select value={activeLibrary} disabled={busy} onChange={(event)=>setLibraryId(event.target.value)}>{libraries.length===0&&<option value="">请先导入资料</option>}{libraries.map((library)=><option value={library.id} key={library.id}>{library.name} · {library.unit_count} 个内容单元</option>)}</select></label><label><span>目标时长（非保证）</span><div className="stepper"><button type="button" aria-label="减少目标时长" disabled={busy||duration<=15} onClick={()=>setDuration(Math.max(15,duration-15))}>−</button><output>{duration} 分钟</output><button type="button" aria-label="增加目标时长" disabled={busy||duration>=180} onClick={()=>setDuration(Math.min(180,duration+15))}>＋</button></div></label></div>
        <div className="source-actions"><Link to="/library"><FolderOpen size={17}/>选择本地资料</Link><Link to="/library"><BookOpen size={17}/>浏览开放目录</Link></div>
        {modelMissing&&<p className="legacy-model-required">生成草稿需要模型。<Link to="/settings">先配置模型与连接</Link>。{!window.go?.main?.App&&<>你也可以<Link to="/">直接学习预制 SQL 项目</Link>。</>}</p>}
        <button className="primary" disabled={busy||!activeLibrary||!goal.trim()||modelMissing}>{busy?<Sparkles className="spin" size={18}/>:<ArrowRight size={18}/>}分析概念与标题</button>
        {libraries.length===0&&<p className="notice"><FileUp size={16}/>请先在资料库导入课程 PDF、PPTX 或讲义。</p>}{error&&!diagnostic&&<p className="error" role="alert">{error}</p>}
      </form>
      <aside className="route-preview" aria-label="资料生成进度"><div className="route-heading"><span className="annotation">学习草稿流程</span><Clock3 size={17}/></div><ol><li className={(library?.unit_count||0)>0?'done':''}>{(library?.unit_count||0)>0?<Check size={14}/>:<span>01</span>}<span>{(library?.unit_count||0)>0?`已载入 ${library?.unit_count} 个内容单元`:'选择已解析的资料'}</span></li><li className={titleState}><span>02</span><span>{session?'候选标题已生成':'分析概念与候选标题'}</span></li><li className={diagnosticState}><span>03</span><span>{diagnostic?.status==='completed'?'路线诊断已完成':'最多 12 题路线诊断'}</span></li><li className={busy&&operation==='course'?'active':error&&operation==='course'?'failed':''}><span>04</span><span>生成课程草稿与 PPTX</span></li></ol><p role="status">{busy?(currentJob?.stage||({resume:'正在恢复学习位置…',discovery:'正在分析所选资料…',diagnostic:'正在生成诊断题…',response:'正在保存回答…',course:'正在生成课程草稿…'}[operation])):'诊断用于规划旧版路线，不是独立后测或正式成绩。'}</p></aside>
    </section>
    {session&&!diagnostic&&<section className="title-results"><header><div><p className="eyebrow">TITLE CANDIDATES</p><h2>选择一条探索路径</h2></div><span>{session.titles.length} 个候选</span></header><div className="title-table">{session.titles.map((title,index)=><button key={title.id} aria-pressed={selected===title.id} disabled={busy} className={selected===title.id?'selected':''} onClick={()=>setSelected(title.id)}><span className="score">{String(index+1).padStart(2,'0')}</span><span><strong>{title.title}</strong><small>{title.reason}</small></span><span className="radio" aria-hidden="true"/></button>)}</div><button className="primary" disabled={!selected||busy||modelMissing} onClick={beginDiagnostic}>开始自适应前测<ArrowRight size={18}/></button></section>}
    {diagnostic&&item&&<section className="diagnostic-panel"><header><div><p className="eyebrow">ROUTE DIAGNOSTIC</p><h2>前测 {diagnostic.answered_item_ids.length+1} / {diagnostic.items.length}</h2></div><span>旧版路线诊断，不计正式成绩</span></header><h3>{item.stem}</h3><AssessmentAnswer key={item.id} item={item} value={answer} onChange={setAnswer} disabled={busy}/><p className="legacy-draft-state" role="status">{answerDraft.saved?'答案草稿已保存在本机':'草稿暂未保存到磁盘，请保留此页面'}</p><button className="primary" disabled={!hasAnswer(answer)||busy} onClick={submitAnswer}>{busy?'正在规划…':'提交并继续'}<ArrowRight size={18}/></button>{error&&<p className="error" role="alert">{error}</p>}</section>}
    {diagnostic?.status==='completed'&&<section className="diagnostic-panel"><h2>前测已完成</h2><p>已保存 {diagnostic.answered_item_ids.length} 次路线诊断作答。接下来生成的课程仍是待验证草稿。</p><button className="primary" disabled={busy} onClick={retryCourse}>{busy?'正在生成…':'生成个性化课程'}<ArrowRight size={18}/></button>{error&&<p className="error" role="alert">{error}</p>}</section>}
  </div>
}
