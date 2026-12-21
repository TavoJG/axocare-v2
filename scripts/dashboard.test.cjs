const {test}=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const path=require('node:path');

function fixture({powerEnabled=true}={}){
  const elements=new Map(), timers=[], requests=[], events=new Map();
  function element(tag='div') {return {tag,textContent:'',value:'24',children:[],style:{},disabled:false,paused:false,classList:{toggle(){},add(){}},setAttribute(key,value){this[key]=value;},replaceChildren(...nodes){this.children=nodes;},append(...nodes){this.children.push(...nodes);},addEventListener(name,callback){this[name]=callback;},pause(){this.paused=true;},load(){},removeAttribute(){},canPlayType(){return '';}};}
  const document={hidden:false,getElementById(id){if(!elements.has(id))elements.set(id,element());return elements.get(id);},createElement:element,createElementNS(_,tag){return element(tag);},addEventListener(name,callback){events.set(name,callback);}};
  let offline=false;
  const now=Date.now();
  const metric={value:18.4,status:'ok',age_s:4,observed_at:new Date(now-4000).toISOString()};
  const fetch=async(url,options)=>{
    requests.push({url,options});
    if(offline)throw Error('offline');
    let data;
    if(url==='/api/v1/current')data={power_monitoring_enabled:powerEnabled,installation_status:'ok',water_temperature_c:metric,room_temperature_c:metric,room_humidity_percent:metric,power_w:metric};
    else if(url.startsWith('/api/v1/history'))data={resolution:'1m',points:[{time:new Date(now-180000),value:18},{time:new Date(now-120000),value:null},{time:new Date(now-60000),value:19}]};
    else if(url==='/api/v1/incidents?limit=10')data=[];
    else if(url==='/api/v1/camera/status')data={state:'starting'};
    else if(url==='/api/v1/camera/session')data={session_id:'viewer',hard_expires_at:new Date(now+300000).toISOString(),playlist_url:'/api/v1/camera/live/index.m3u8'};
    else throw Error('unexpected request');
    return {ok:true,status:options.method==='DELETE'?204:200,json:async()=>data};
  };
  const context={document,window:{addEventListener(){}},fetch,URLSearchParams,Date,console,setInterval(callback){timers.push(callback);return timers.length;},clearInterval(){},setTimeout(){return 1;},clearTimeout(){}};
  vm.runInNewContext(fs.readFileSync(path.join(__dirname,'../internal/dashboard/assets/app.js'),'utf8'),context);
  return {elements,document,timers,requests,events,setOffline(){offline=true;}};
}
const flush=()=>new Promise(resolve=>setImmediate(resolve));

test('dashboard renders readings and preserves chart gaps without starting camera',async()=>{
  const f=fixture();await flush();
  assert.equal(f.elements.get('water-value').textContent,'18.4');
  assert.equal(f.elements.get('connection').textContent,'Monitoring');
  assert.equal(f.requests.filter(r=>r.url.includes('/camera/')).length,0);
  const svg=f.elements.get('chart').children[0];
  const curve=svg.children.find(node=>node.tag==='path');
  assert.equal((curve.d.match(/M/g)||[]).length,2,'null bucket must break the chart path');
});
test('failed refresh labels retained numbers as stale',async()=>{
  const f=fixture();await flush();f.setOffline();f.timers[0]();await flush();
  assert.equal(f.elements.get('water-value').textContent,'18.4');
  assert.equal(f.elements.get('connection').textContent,'Connection unavailable');
  assert.match(f.elements.get('water-status').textContent,/Connection lost/);
});
test('live view starts explicitly and releases its lease when hidden',async()=>{
  const f=fixture();await flush();await f.elements.get('watch').click();
  assert.equal(f.requests.filter(r=>r.url==='/api/v1/camera/session'&&r.options.method==='POST').length,1);
  f.document.hidden=true;f.events.get('visibilitychange')();await flush();
  assert.equal(f.requests.filter(r=>r.url==='/api/v1/camera/session'&&r.options.method==='DELETE').length,1);
  assert.match(f.elements.get('camera-message').textContent,/hidden/);
});

test('intentionally excluded power monitoring hides the chiller card',async()=>{
  const f=fixture({powerEnabled:false});await flush();
  assert.equal(f.elements.get('power-card').hidden,true);
  assert.equal(f.elements.get('connection').textContent,'Monitoring');
});
