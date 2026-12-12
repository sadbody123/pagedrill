import { installDesktopFixture } from './desktop-fixture';
import { expect, test, type Page } from '@playwright/test';

async function expectNoHorizontalOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(1);
}

test('restored pretest advances from an unanswered item and retries course generation', async ({ page }, testInfo) => {
  await page.addInitScript(() => {
    const listeners = new Map<string, Set<(payload: unknown) => void>>();
    const session = {id:'saved-session',goal:'理解学习率',library_id:'library',status:'diagnostic',titles:[{id:'title',title:'学习率路线',score:.9,reason:'覆盖核心概念'}],concepts:[],created_at:'2026-09-01T00:00:00Z'};
    const diagnostic = {id:'diagnostic',session_id:session.id,status:'active',answered_item_ids:['answered'],pending_item_ids:['pending'],created_at:session.created_at,items:[
      {id:'answered',item_type:'single_choice',stem:'已经答过的题目',options:['一','二'],concept_ids:[],evidence_refs:[],difficulty:.4},
      {id:'pending',item_type:'single_choice',stem:'重启后接着回答的题目',options:['增大步长','减小步长'],concept_ids:[],evidence_refs:[],difficulty:.4},
    ]};
    let responses = 0;
    let courseAttempts = 0;
    Object.assign(window, {runtime:{EventsOn(name: string, callback: (payload: unknown) => void) {
      const set = listeners.get(name) || new Set();set.add(callback);listeners.set(name,set);return () => set.delete(callback);
    }}, go:{main:{App:{
      async Bootstrap(){return {app_name:'PageDrill',version:'test',model_ready:true,libraries:[{id:'library',name:'讲义',unit_count:10}],active_jobs:[],recent_jobs:[],learning_map:{concepts:[]}}},
      async ListCourses(){return []},async ListDiscoveries(){return [session]},
      async ResumeDiscovery(){return structuredClone({session,selected_title_id:'title',duration_minutes:75,diagnostic})},
      async SubmitResponse(input: {item_id: string}){
        if(input.item_id !== 'pending' || ++responses !== 1) throw new Error('重复作答');
        diagnostic.status='completed';diagnostic.answered_item_ids.push('pending');diagnostic.pending_item_ids=[];
        return {diagnostic_complete:true};
      },
      async QueueCourse(){
        if(++courseAttempts === 1)throw new Error('模型暂时不可用');
        listeners.get('job.completed')?.forEach((callback)=>callback({id:'course-job',result:{id:'restored-course'}}));
        return {id:'course-job',status:'queued'};
      },
      async GetCourse(){return {id:'restored-course',title:'恢复后的学习率课程',status:'ready',plan_revision:1,mode:'full',pages:[{id:'page',order_index:0,title:'学习率与步长',bullets:['学习率控制步长'],concept_ids:[],evidence_refs:[],route_state:'selected',completed:false}],pptx_path:'',created_at:session.created_at}},
    }}}});
  });
  await page.goto('/history');
  await page.getByRole('link', {name:/理解学习率.*继续探索/}).click();
  await expect(page.getByRole('heading', {name:'前测 2 / 2'})).toBeVisible();
  await expect(page.getByText('已经答过的题目')).toHaveCount(0);
  await page.reload();
  await expect(page.getByText('重启后接着回答的题目')).toBeVisible();
  await page.getByRole('button', {name:/减小步长/}).click();
  await page.getByRole('button', {name:'提交并继续'}).click();
  await expect(page.getByRole('heading', {name:'前测已完成'})).toBeVisible();
  await expect(page.getByText('模型暂时不可用').first()).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await page.screenshot({path:testInfo.outputPath('resumed-diagnostic.png'),fullPage:true});
  await page.getByRole('button', {name:'生成个性化课程'}).click();
  await expect(page.getByRole('heading', {name:'学习率与步长'})).toBeVisible();
  await expect(page).toHaveURL(/\/course\/restored-course$/);
});

test('adaptive pretest sends typed multiple-choice and false answers', async ({ page }) => {
  await page.addInitScript(() => {
    const session = {id:'typed-session',goal:'理解证据',library_id:'library',status:'diagnostic',titles:[],concepts:[],created_at:'2026-09-01T00:00:00Z'};
    const diagnostic = {id:'typed-diagnostic',session_id:session.id,status:'active',answered_item_ids:[] as string[],pending_item_ids:['multi','judgement'],created_at:session.created_at,items:[
      {id:'multi',item_type:'multiple_choice',stem:'选择两个有效证据',options:['资料来源','无来源断言','原始页码'],concept_ids:[],evidence_refs:[],difficulty:.4},
      {id:'judgement',item_type:'true_false',stem:'没有来源也能确认事实',concept_ids:[],evidence_refs:[],difficulty:.4},
    ]};
    const answers: unknown[] = [];
    Object.assign(window, {answers,runtime:{EventsOn(){return () => {}}},go:{main:{App:{
      async Bootstrap(){return {app_name:'PageDrill',version:'test',model_ready:true,libraries:[{id:'library',name:'讲义',unit_count:1}],active_jobs:[],recent_jobs:[],learning_map:{concepts:[]}}},
      async ResumeDiscovery(){return structuredClone({session,selected_title_id:'title',duration_minutes:30,diagnostic})},
      async SubmitResponse(input:{item_id:string;response:unknown}){
        if(input.item_id!==diagnostic.pending_item_ids[0])throw new Error('题目顺序错误');
        answers.push(input.response);
        diagnostic.answered_item_ids.push(input.item_id);diagnostic.pending_item_ids.shift();
        if(!diagnostic.pending_item_ids.length)diagnostic.status='completed';
        return {diagnostic_complete:diagnostic.status==='completed'};
      },
      async QueueCourse(){throw new Error('课程生成暂不可用')},
    }}}});
  });
  await page.goto('/?session=typed-session');
  await page.getByRole('button', {name:/C.*原始页码/}).click();
  await page.getByRole('button', {name:/A.*资料来源/}).click();
  await page.getByRole('button', {name:'提交并继续'}).click();
  await expect(page.getByText('没有来源也能确认事实')).toBeVisible();
  await page.getByRole('button', {name:'错误'}).click();
  await page.getByRole('button', {name:'提交并继续'}).click();
  await expect(page.getByText('课程生成暂不可用')).toBeVisible();
  expect(await page.evaluate(() => (window as unknown as {answers:unknown[]}).answers)).toEqual([['A','C'],false]);
  await expectNoHorizontalOverflow(page);
});

test('course practice submits numeric and short-answer responses', async ({ page }) => {
  const pageErrors: string[] = [];
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.addInitScript(() => {
    const listeners = new Map<string,Set<(payload:unknown)=>void>>();
    const answers: unknown[] = [];
    const course = {id:'typed-course',title:'证据练习',status:'ready',plan_revision:1,mode:'full',pptx_path:'',created_at:'2026-09-01T00:00:00Z',pages:[
      {id:'numeric-page',order_index:0,title:'数值推断',bullets:['估算变化量'],concept_ids:[],evidence_refs:[],route_state:'selected',completed:false},
      {id:'short-page',order_index:1,title:'解释结论',bullets:['说明证据'],concept_ids:[],evidence_refs:[],route_state:'selected',completed:false},
    ]};
    let practiceCount = 0;
    Object.assign(window, {answers,runtime:{EventsOn(name:string,callback:(payload:unknown)=>void){const set=listeners.get(name)||new Set();set.add(callback);listeners.set(name,set);return ()=>set.delete(callback)}},go:{main:{App:{
      async Bootstrap(){return {app_name:'PageDrill',version:'test',model_ready:true,libraries:[],active_jobs:[],recent_jobs:[],learning_map:{concepts:[]}}},
      async GetCourse(){return course},
      async QueuePractice(input:{page_id:string}){
        const id=`practice-job-${++practiceCount}`;
        const itemType=input.page_id==='numeric-page'?'numeric':'short_answer';
        queueMicrotask(()=>listeners.get('job.completed')?.forEach((callback)=>callback({id,result:{id:`practice-${practiceCount}`,course_id:course.id,page_id:input.page_id,status:'active',created_at:course.created_at,items:[{id:`item-${practiceCount}`,item_type:itemType,stem:itemType==='numeric'?'变化量是多少？':'解释你的结论',concept_ids:[],evidence_refs:[],difficulty:.5}]}})));
        return {id,status:'queued'};
      },
      async SubmitPractice(input:{response:unknown}){answers.push(input.response);return {grade:{correct:true,updates_bkt:true},mastery:{concepts:[]}}},
    }}}});
  });
  await page.goto('/course/typed-course');
  await expect(page.getByRole('heading', {name:'数值推断'})).toBeVisible();
  expect(pageErrors).toEqual([]);
  await page.getByRole('button', {name:'开始'}).click();
  await page.getByRole('spinbutton', {name:'数值答案'}).fill('0.25');
  await page.getByRole('button', {name:'提交答案'}).click();
  await expect(page.getByText('与参考答案一致')).toBeVisible();
  await page.getByRole('button', {name:/02.*解释结论/}).click();
  await page.getByRole('button', {name:'开始'}).click();
  await page.getByRole('textbox', {name:'简答'}).fill('因为原始资料支持这个结论');
  await page.getByRole('button', {name:'提交答案'}).click();
  expect(await page.evaluate(() => (window as unknown as {answers:unknown[]}).answers)).toEqual(['0.25','因为原始资料支持这个结论']);
  await expectNoHorizontalOverflow(page);
});

test('folder picker imports the selected directory and ignores cancellation', async ({ page }) => {
  await page.addInitScript(() => {
    let chosen = false;
    Object.assign(window, {go:{main:{App:{
      async Bootstrap(){return {app_name:'PageDrill',version:'test',model_ready:false,libraries:[{id:'library',name:'讲义',unit_count:0}],active_jobs:[],recent_jobs:[],learning_map:{concepts:[]}}},
      async ChooseSourceFolder(){if(!chosen){chosen=true;return ''}return 'C:\\Courses'},
      async ImportSources(input:{library_id:string;paths:string[]}){if(input.library_id!=='library'||input.paths.length!==1||input.paths[0]!=='C:\\Courses')throw new Error('导入路径错误');return {id:'folder-job',status:'queued'}},
    }}}});
  });
  await page.goto('/library');
  await page.getByRole('button', {name:'导入文件夹'}).click();
  await expect(page.getByText(/已创建导入任务/)).toHaveCount(0);
  await page.getByRole('button', {name:'导入文件夹'}).click();
  await expect(page.getByText('已创建导入任务 folder-j')).toBeVisible();
});

test('blocked task retry surfaces errors and queues the same task', async ({ page }, testInfo) => {
  await page.addInitScript(() => {
    let attempts = 0;
    const job = {id:'blocked-job',kind:'start_discovery',status:'blocked',stage:'blocked',progress:10,error:{code:'MODEL_REQUIRED',message:'需要先配置模型',recoverable:true,action:'打开设置'}};
    const native = {
      async Bootstrap() {
        return {app_name:'PageDrill',version:'test',model_ready:false,libraries:[],active_jobs:[],recent_jobs:[job],learning_map:{concepts:[]}};
      },
      async RetryJob(id: string) {
        if (id !== job.id) throw new Error('任务 ID 不匹配');
        if (++attempts === 1) throw new Error('暂时无法重试');
        job.status = 'queued';
        job.stage = 'queued';
      },
    };
    Object.assign(window, {go:{main:{App:native}}});
  });
  await page.goto('/');
  await page.getByRole('link', {name:'资料库'}).click();
  await expect(page.getByText('需要先配置模型 · 打开设置')).toBeVisible();
  await page.getByRole('button', {name:'重试任务'}).click();
  await expect(page.getByText('暂时无法重试')).toBeVisible();
  await expect(page.getByRole('button', {name:'重试任务'})).toBeEnabled();
  await page.getByRole('button', {name:'重试任务'}).click();
  await expect(page.getByText('任务已重新排队。')).toBeVisible();
  await expect(page.getByRole('button', {name:'重试任务'})).toHaveCount(0);
  await expectNoHorizontalOverflow(page);
  await page.screenshot({path:testInfo.outputPath('retried-task.png'),fullPage:true});
});

test('desktop exploration and keyboard learning-map flow', async ({ page }, testInfo) => {
  await installDesktopFixture(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  await expect(page.getByRole('heading', { name: '今天想弄懂什么？' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'PageDrill 首页' })).toBeVisible();
  await expectNoHorizontalOverflow(page);

  await page.getByRole('link', { name: '旧版学习记录' }).click();
  const mapLink = page.getByRole('link', { name: '旧版学习地图', exact: true });
  await mapLink.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: '学习地图' })).toBeVisible();
  await expect(page.getByRole('heading', { name: '损失函数', level: 2 })).toBeVisible();
  const desktopScreenshot = testInfo.outputPath('desktop-learning-map.png');
  await page.screenshot({ path: desktopScreenshot, fullPage: true });
  await testInfo.attach('desktop-learning-map', { path: desktopScreenshot, contentType: 'image/png' });
  await page.getByRole('button', { name: '列表' }).click();
  await expect(page.getByRole('table')).toBeVisible();
  await expectNoHorizontalOverflow(page);

  await page.getByRole('link', { name: '资料库' }).click();
  await expect(page.getByRole('checkbox', { name: /允许云端处理必要摘录/ })).not.toBeChecked();
  await expectNoHorizontalOverflow(page);
  const libraryScreenshot = testInfo.outputPath('desktop-library-privacy.png');
  await page.screenshot({ path: libraryScreenshot, fullPage: true });
  await testInfo.attach('desktop-library-privacy', { path: libraryScreenshot, contentType: 'image/png' });
});

test('course reader shows the parsed page and opens the saved original', async ({ page }) => {
  await installDesktopFixture(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/course/demo-course');
  await expect(page.getByRole('heading', { name: '为什么沿负梯度前进' })).toBeVisible();
  await page.getByRole('button', { name: '资料并排阅读' }).click();
  const fullPage = page.getByText('学习率控制每一次更新的步长。');
  await expect(fullPage).toHaveCount(2);
  await expect(fullPage.first()).toBeVisible();
  await page.getByRole('button', { name: '打开原件（第 12 页）' }).click();
  await expect(page.getByText('已打开保存的原件。机器学习讲义 · 第 12 页')).toBeVisible();
});

test('narrow viewport keeps the primary workflow readable', async ({ page }, testInfo) => {
  await installDesktopFixture(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  await expect(page.getByRole('heading', { name: '今天想弄懂什么？' })).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await page.getByRole('button', { name: '更多', exact: true }).click();
  await page.getByRole('link', { name: '旧版学习地图', exact: true }).click();
  await expect(page.getByRole('heading', { name: '收敛', level: 2 })).toHaveCount(1);
  await expectNoHorizontalOverflow(page);

  await page.getByRole('link', { name: '资料库' }).click();
  await expect(page.getByRole('checkbox', { name: /允许云端处理必要摘录/ })).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await page.getByRole('button', { name: '更多', exact: true }).click();
  await page.getByRole('link', { name: '旧版学习地图', exact: true }).click();

  const narrowScreenshot = testInfo.outputPath('narrow-learning-map.png');
  await page.screenshot({ path: narrowScreenshot, fullPage: true });
  await testInfo.attach('narrow-learning-map', { path: narrowScreenshot, contentType: 'image/png' });
});
