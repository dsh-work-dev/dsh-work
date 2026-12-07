import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import ts from 'typescript';
import {readFileSync} from 'node:fs';
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return{promise,resolve}};
const tick=()=>new Promise(resolve=>setImmediate(resolve));
test('initial lifecycle renders before inventory and cannot overwrite a newer event',async()=>{
 const source=readFileSync(new URL('../src/startup.ts',import.meta.url),'utf8');
 const body=source.slice(source.indexOf('  async function initialize()'),source.indexOf('  void initialize();'));
 const status=deferred(),inventory=deferred(),rendered=[];
 const context=vm.createContext({HostService:{GetLocale:async()=> 'en',GetStatus:()=>status.promise},fetchCapabilities:async()=>({runtimeInstall:{available:true}}),capabilities:undefined,applyLocale(){},status:{state:'Starting'},lifecycleRevision:0,render(){rendered.push(context.status.state)},refreshEnvironment:()=>inventory.promise,connectionFailed:false,lastError:'',prepareInitialEnvironment(){},poll:async()=>{},showError:e=>{throw e},t:x=>x});
 vm.runInContext(ts.transpileModule(body+'\nglobalThis.begin=initialize',{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,context);
 const running=context.begin();await tick();context.lifecycleRevision++;context.status={state:'Failed'};status.resolve({state:'Starting'});await tick();
 assert.deepEqual(rendered,['Failed']);inventory.resolve();await running;assert.equal(context.status.state,'Failed');
});

test('fresh unconfigured startup waits for explicit setup instead of auto-bootstrapping', async () => {
 const source = readFileSync(new URL('../src/startup.ts', import.meta.url), 'utf8');
 const body = source.slice(source.indexOf('  function prepareInitialEnvironment()'), source.indexOf('  function formatEmbeddedBrowserProgress('));
 const calls = [];
 const context = vm.createContext({
   busy: false, disposed: false, customizeMode: false, connectionFailed: false,
   capabilities: {runtimeInstall: {available: true}},
   snapshot: {bootstrapDshVersion: '0.2.2-rc.1', configured: {runtimeId: 'existing'}},
   status: {error: {code: 'PROFILE_REQUIRED'}},
   active: () => false,
   shouldShowFirstRunSetup: ({snapshot, status, customizeMode, active, busy, connectionFailed}) =>
     Boolean(snapshot && !snapshot.configured && !snapshot.current && !snapshot.knownGood && status.error?.code === 'PROFILE_REQUIRED' && !customizeMode && !active && !busy && !connectionFailed),
   refreshStartupReleases: () => calls.push('refresh'),
 });
 vm.runInContext(ts.transpileModule(body, {compilerOptions: {target: ts.ScriptTarget.ES2022}}).outputText, context);
 context.prepareInitialEnvironment();
 context.snapshot.configured = undefined;
 context.prepareInitialEnvironment();
 context.customizeMode = true;
 context.prepareInitialEnvironment();
 assert.deepEqual(calls, ['refresh', 'refresh']);
});

test('startup skips release discovery when runtime installation capability is unavailable', async () => {
 const source = readFileSync(new URL('../src/startup.ts', import.meta.url), 'utf8');
 const body = source.slice(source.indexOf('  function prepareInitialEnvironment()'), source.indexOf('  function formatEmbeddedBrowserProgress('));
 const calls = [];
 const context = vm.createContext({
   busy: false, disposed: false, customizeMode: false, connectionFailed: false,
   capabilities: {runtimeInstall: {available: false, reason: 'PLATFORM_UNSUPPORTED'}},
   snapshot: {bootstrapDshVersion: '0.2.2-rc.1'},
   status: {error: {code: 'PROFILE_REQUIRED'}},
   active: () => false,
   shouldShowFirstRunSetup: () => false,
   refreshStartupReleases: () => calls.push('refresh'),
 });
 vm.runInContext(ts.transpileModule(body, {compilerOptions: {target: ts.ScriptTarget.ES2022}}).outputText, context);
 context.prepareInitialEnvironment();
 assert.deepEqual(calls, []);
});

test('startup release discovery waits for Node installation and skips an available DSH selection', () => {
 const source = readFileSync(new URL('../src/startup.ts', import.meta.url), 'utf8');
 const body = source.slice(source.indexOf('  function refreshStartupReleases()'), source.indexOf('  function prepareInitialEnvironment()'));
 const refreshReleases = () => {};
 const actions = [];
 const context = vm.createContext({
   busy: false, hostActive: false, nodeInstalled: false, runtimeInstalled: false, versionAvailable: false,
   active: () => context.hostActive,
   installedNode: () => context.nodeInstalled,
   installedRuntime: () => context.runtimeInstalled,
   downloadableVersion: () => context.versionAvailable,
   action: work => { actions.push(work); },
   refreshReleases,
 });
 vm.runInContext(ts.transpileModule(body, {compilerOptions: {target: ts.ScriptTarget.ES2022}}).outputText, context);
 context.refreshStartupReleases();
 context.nodeInstalled = true;
 context.busy = true;
 context.refreshStartupReleases();
 context.busy = false;
 context.hostActive = true;
 context.refreshStartupReleases();
 context.hostActive = false;
 context.versionAvailable = true;
 context.refreshStartupReleases();
 context.versionAvailable = false;
 context.runtimeInstalled = true;
 context.refreshStartupReleases();
 assert.deepEqual(actions, []);
 context.runtimeInstalled = false;
 context.refreshStartupReleases();
 assert.deepEqual(actions, [refreshReleases]);
});
