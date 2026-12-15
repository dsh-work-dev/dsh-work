import {createRequire} from 'node:module';
import {pathToFileURL} from 'node:url';
export const inject=['agents','sessions','tools','systemPrompt','webServer','connection'];
export async function apply(ctx,config){
 const require=createRequire(config.cli);
 const {assembleContextFor}=await import(pathToFileURL(require.resolve('@deepseek-ai/dsh-agent')).href);
 const {ToolStep}=await import(pathToFileURL(require.resolve('@deepseek-ai/dsh-tools/pipeline')).href);
 const computer=config.computer==='true',product=config.product==='true'||computer,prefix=computer?'my_computer_':'my_browser_';
 const modelContract=config.modelContract==='true';
 let turn;
 if(modelContract){
  const {DeepSeekAdapter,resolveAdapterOptions}=require('@deepseek-ai/dsh-llm-deepseek');
  const options=resolveAdapterOptions({baseURL:'http://offline.invalid',models:[{id:'fixture-vision',inputModalities:['text','image']}]});
  const adapter=new DeepSeekAdapter({options:()=>options,resolveAuth:async()=>{throw Error('fixture prohibits model requests')}});
  if(config.witness){
   const {ownedTurn}=await import('./owned-turn.mjs');
   turn=ownedTurn(ctx,config,adapter,require('@deepseek-ai/dsh-llm').createUserMessage);
  }
  ctx.effect(()=>ctx.get('llm').registerAdapter(['fixture-offline'],adapter));
 }
 const handles=new Map();let old,approvalOutcome='rejected',testTurn=0;
 if(product)ctx.on('approval/request',(request,next)=>request.toolName.startsWith(prefix)?approvalOutcome:next(),{prepend:true,global:true});
 ctx.effect(()=>ctx.webServer.register({kind:'exact',path:'/__dshwork/automation-fixture',auth:'anonymous',handler:async(req,res)=>{
  if(!ctx.connection.isTrustedRequest(req) || req.headers['x-dsh-work-token']!==config.token){res.writeHead(403);res.end();return}
  try{
   const u=new URL(req.url,'http://localhost'),action=u.searchParams.get('action'),id=u.searchParams.get('id')||'a';let value;
   if(action==='create') {const parent=handles.get(u.searchParams.get('parent'))?.agent;const h=await ctx.agents.create({sessionId:id,...(modelContract?{agentOptions:{provider:'fixture-offline',model:'fixture-vision'}}:{}),meta:{cwd:config.cwd,...(parent?{parentSession:parent.session.id}:{})}});handles.set(id,h);if(turn)turn.start(h.agent);else if(computer)h.agent.session.append('turn/start',{turn:++testTurn});value={id:h.agent.id};}
   const agent=handles.get(id)?.agent;
   if(action==='owned-step'&&turn&&id==='owned')value=await turn.step(u.searchParams.get('op'),agent);
   if(action==='owned-finish'&&turn&&id==='owned')value=turn.finish();
   if(action==='visual'){
    const turn=++testTurn;
    agent.session.append('turn/start',{turn});
    const {promise:finished,resolve}=Promise.withResolvers();
    const target={appName:'Sample',appId:'sample',windowId:'123'};
    ctx.emit('cua/operation-submit',{sessionId:id,method:'click',target,finished});
    await ctx.parallel('cua/operation-prepare',{sessionId:id,method:'click',windowId:target.windowId,
      input:{type:'pointer',x:21,y:39,gesture:{kind:'click',count:1,holdMs:0}}});
    resolve({});
    await finished;
    agent.session.append('turn/end',{turn,reason:{kind:'completed'}});
    value={preview:ctx.get('cuaPreviewPreference')?.available(),animation:ctx.get('cuaAnimationPreference')?.available()};
   }
   if(action==='cua') value={provider:!!ctx.get('computerUse'),tools:agent.ctx.tools.getAll(agent).map(t=>t.name).filter(n=>n==='cua'||n==='cua_run_code')};
   if(action==='schemas'){const signal=new AbortController().signal;const toolStep=ToolStep.capture(agent.ctx.tools,agent);const assembled=await ctx.systemPrompt.assemble({...assembleContextFor(agent,signal),toolStep,modelSelection:modelContract?{provider:'fixture-offline',model:'fixture-vision'}:{provider:'fixture-offline',model:'fixture'}});value=assembled.tools.filter(s=>product?s.name.startsWith(prefix):s.name==='my_automation_probe');if(value.length&&!old&&!product)old=toolStep;}
   if(action==='approval'&&product){approvalOutcome=u.searchParams.get('outcome')==='allowed-once'?'allowed-once':'rejected';value={changed:true}}
   if(action==='call'||action==='old'||action==='bad'){
    const run=async signal=>(await ctx.tools.execute({calls:[{type:'tool-call',id:crypto.randomUUID(),name:product?u.searchParams.get('tool'):'my_automation_probe',arguments:product?u.searchParams.get('args')||'{}':JSON.stringify(action==='bad'?{session:'b'}:{})}],signal,agent,...(action==='old'?{toolStep:old}:{})})).results[0].result;
    if(computer)value=await run(new AbortController().signal);else if(product){const turn=++testTurn;agent.session.append('turn/start',{turn});try{value=await run(new AbortController().signal)}finally{agent.session.append('turn/end',{turn,reason:{kind:'completed'}})}}else value=await run(new AbortController().signal);
   }
   if(action==='child-complete'){const h=await ctx.agents.create({meta:{cwd:config.cwd,parentSession:agent.session.id}});try{h.agent.session.append('turn/start',{turn:1});h.agent.session.append('turn/end',{turn:1,reason:{kind:'completed'}});value={childCompleted:true}}finally{await h.dispose()}}
   if(action==='complete'){agent.session.append('turn/end',{turn:testTurn,reason:{kind:'completed'}});value={completed:true}}
   if(action==='message'){agent.session.append('user/message',{source:{kind:'user'},content:[]});value={message:true}}
   if(action==='stop'){agent.session.append('turn/start',{turn:1});agent.session.append('turn/end',{turn:1,reason:{kind:'aborted',reason:{kind:'user'}}});value={stopped:true}}
   if(action==='dispose'){await handles.get(id).dispose();handles.delete(id);value={disposed:true}}
   res.writeHead(200);res.end(JSON.stringify(value??{}));
  }catch(error){res.writeHead(200);res.end(JSON.stringify({error:String(error),cause:error?.cause&&String(error.cause)}))}
 }}));
 ctx.effect(()=>async()=>{for(const h of handles.values())await h.dispose()});
}
