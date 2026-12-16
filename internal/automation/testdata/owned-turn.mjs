// Drive a real Agent loop with fixed tool calls. Nothing is sent to a model.
// Hold each next step until the test checks the previous native side effect.
export function ownedTurn(ctx,config,adapter,createUserMessage){
  // On Windows win.scroll() sends system input. Exercise real content scrolling
  // through the Windows UIA Scroll pattern without activating the target.
  const steps={
       observe:`var app=await cua.getApp(${JSON.stringify(config.witness)});
         var windows=await app.getWindows();
         var target=windows.find(w=>w.windowId===${JSON.stringify(config.window)} && w.title==="Owned Cua acceptance fixture");
         if(!target)throw Error("test window missing: "+JSON.stringify(windows));
         var win=await app.getWindow(target.windowId);`,
       click:x=>`console.log("clicked",await win.click([${x},500],{relative:true}));`,
       scroll:`var tree=await win.getAccessibilityTree({details:true,maxElements:10});
         var list=tree.match(/\\[([0-9/]+)\\] List "Scroll rows"/)?.[1];
         if(!list) throw Error("owned scrollable list unavailable");
         console.log("scrolled",await win.performAction(list,"Scroll.Scroll",{horizontalAmount:"NoAmount",verticalAmount:"SmallIncrement"}));`
     };

 // Hosted Windows uses the provider's UIA observation for relative input.
 // Report its screenshot result independently of the accessibility tree.
 if(config.observation==='uia'){
   steps.observe+=`var captured;
     try {
       var image=await win.getScreenshot();
       captured="screenshot "+image.width+" "+image.height;
     } catch(e) {
       if(!String(e.message).includes("0x80070057"))throw e;
       captured="screenshot unavailable 0x80070057";
     }
     var tree=await win.getAccessibilityTree({details:true,maxElements:10});
     if(!tree.includes('List "Scroll rows"'))throw Error("owned list missing");
     console.log("observed Scroll rows",captured);`;
 }else{
   steps.observe+=`var image=await win.getScreenshot();
     console.log("observed",image.width,image.height);`;
 }
 if(process.platform==='darwin'){
   // The macOS helper posts these operations to the selected window's PID.
   steps.observe=`var app=await cua.getApp(${JSON.stringify(config.pid)});
     var win=await app.getWindow(${JSON.stringify(config.window)});
     var image=await win.getScreenshot();
     console.log("observed",image.width,image.height);`;
   steps.scroll='console.log("scrolled",await win.scroll({x:500,y:500,relative:true,deltaLinesX:0,deltaLinesY:-3}));';
 }

 let owner,approvals=0,introduced=false,clicks=0,previous,waiting,ended;
 ctx.on('user-questions/request',(request,next)=>{
   const [q]=request.questions;
   if(request.agent!==owner || config.engine!=='official' || request.questions.length!==1) return next();
   // RC3 introduces Computer Use before asking for permission. Acknowledging
   // that notice must never count as granting access to the witness.
   if(q?.id==='cua-first-use' && q.detail && !q.intent && q.options?.length===1 && q.options[0].label==='Got it'){
     if(introduced || approvals) throw Error('unexpected repeated Computer Use introduction');
     introduced=true;
     return {answers:[{id:q.id,selected:['Got it']}]};
   }
   if(q?.id!=='cua-app-access') return next();
   const name=q.intent?.subject?.name;
   if(!/^e71-witness(?:\.exe)?$/i.test(name)) throw Error('unexpected authorization target: '+name);
   approvals++;
   return {answers:[{id:q.id,selected:['Allow for this session']}]};
 },{prepend:true,global:true});
 ctx.on('session/event',(session,event)=>{
   if(session===owner?.session&&event.type==='turn/end')ended=event.data.reason.kind;
 });
 adapter.prepareCall=async(provider,model)=>({
  model: await adapter.resolveModel(provider,model),
  async *stream({signal,messages,tools,purpose}){
    if(purpose){yield {type:'finish',reason:{kind:'stop'}};return}
    const result=messages.findLast(m=>m.role==='tool');
    const output=result?.content.filter(b=>b.type==='text').map(b=>b.text).join(' ')||'';
    previous={approvals,introduced,failed:result?.isError||false,output:output.slice(0,200),image:result?.content.some(b=>b.type==='image')};
    const gate=waiting=Promise.withResolvers();
    const abort=()=>gate.resolve(null);
    signal?.addEventListener('abort',abort,{once:true});
    const op=await gate.promise;
    signal?.removeEventListener('abort',abort);
    if(!op){signal?.throwIfAborted();yield {type:'finish',reason:{kind:'stop'}};return}
    const auv=config.engine==='auv';
    const name=auv?'my_computer_'+op:'cua_run_code';
    if(!tools.some(t=>t.name===name))throw Error(name+' unavailable in assembled tools');
    if(tools.some(t=>auv?t.name==='cua_run_code':t.name.startsWith('my_computer_')))
      throw Error('inactive computer engine exposed tools');
    // Move within the same Windows button so returning to the preview
    // exercises the animator's origin as well as the scroll destination.
    const x=op==='click' && process.platform==='win32' && ++clicks===2 ? 400 : 500;
    let args={code:op==='click'?steps.click(x):steps[op],description:'Check the isolated acceptance window'};
    if(auv){
      args={pid:Number(config.pid),window_id:Number(config.window)};
      if(op!=='observe'){
        const line=output.split('\n').find(s=>s.startsWith('computer_observation '));
        const obs=JSON.parse(line.slice('computer_observation '.length));
        if(obs.pid!==args.pid||obs.window_id!==args.window_id||!obs.snapshot_id)throw Error('unexpected observation');
        args.snapshot_id=obs.snapshot_id;
        if(op==='click'){args.x=obs.screenshot_width*x/1000;args.y=obs.screenshot_height/2}
        else args.direction='down';
      }
    }
    const block={type:'tool-call',name,id:crypto.randomUUID(),arguments:JSON.stringify(args)};
    yield {type:'block-start',index:0,blockType:block.type};
    yield {type:'tool-call-delta',index:0,name,id:block.id,argumentsDelta:block.arguments};
    yield {type:'block-end',index:0,block};
    yield {type:'finish',reason:{kind:'tool-calls'}};
  }
 });
 const ready=async()=>{
   for(let i=0;i<1000&&!waiting&&!ended;i++)await new Promise(resolve=>setTimeout(resolve,20));
   if(!waiting||ended)throw Error('offline agent not waiting: '+(ended??owner.status));
 };
 return {
   finish(){
     const state={status:owner.status,ended};
     if(config.engine==='auv')waiting?.resolve(null);
     return state;
   },
   start(agent){
     owner=agent;
     agent.followup(createUserMessage({source:{kind:'user'},content:[{type:'text',text:'Use the owned acceptance window.'}]}));
   },
   async step(op,agent){
     if(owner!==agent||!Object.hasOwn(steps,op))throw Error('unexpected task');
     await ready();
     const gate=waiting;
     waiting=undefined;
     gate.resolve(op);
     await ready();
     return previous;
   }
 };
}
