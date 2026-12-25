const {test}=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const path=require('node:path');

function fixture({powerEnabled=true,historyPoints,historyFailure,historyResponse}={}){
  const elements=new Map(), timers=[], requests=[], events=new Map();
  function element(tag='div') {return {tag,textContent:'',value:'24',children:[],style:{},disabled:false,paused:false,classList:{toggle(){},add(){}},setAttribute(key,value){this[key]=value;},replaceChildren(...nodes){this.children=nodes;},append(...nodes){this.children.push(...nodes);},addEventListener(name,callback){this[name]=callback;},pause(){this.paused=true;},load(){},removeAttribute(){},canPlayType(){return '';}};}
  const document={hidden:false,getElementById(id){if(!elements.has(id)){elements.set(id,element());if(id.endsWith('-min')||id.endsWith('-max'))elements.get(id).value='';}return elements.get(id);},createElement:element,createElementNS(_,tag){return element(tag);},addEventListener(name,callback){events.set(name,callback);}};
  let offline=false;
  const now=Date.now();
  const metric={value:18.4,status:'ok',age_s:4,observed_at:new Date(now-4000).toISOString()};
  const fetch=async(url,options)=>{
    requests.push({url,options});
    if(offline)throw Error('offline');
    let data;
    if(url==='/api/v1/current')data={power_monitoring_enabled:powerEnabled,installation_status:'ok',water_temperature_c:metric,room_temperature_c:metric,room_humidity_percent:metric,power_w:metric};
    else if(url.startsWith('/api/v1/history')){
      const metric=new URLSearchParams(url.split('?')[1]).get('metric');
      if(metric===historyFailure)throw Error('history unavailable');
      if(historyResponse)return historyResponse(url);
      data={resolution:'1m',points:historyPoints??[{time:new Date(now-180000),value:18},{time:new Date(now-120000),value:null},{time:new Date(now-60000),value:19}]};
    }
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

const chartSVG=(f,id='chart')=>f.elements.get(id).children[0];
const curve=(f,id='chart')=>chartSVG(f,id).children.find(node=>node.tag==='path');
const axisLabels=(f,id='chart')=>chartSVG(f,id).children.filter(node=>node.tag==='text').slice(0,5).map(node=>node.textContent);

test('all three histories request the correct metric and preserve gaps',async()=>{
  const f=fixture();await flush();
  const metrics=f.requests.filter(r=>r.url.startsWith('/api/v1/history')).map(r=>new URLSearchParams(r.url.split('?')[1]).get('metric'));
  assert.deepEqual(metrics,['water_temperature_c','room_temperature_c','room_humidity_percent']);
  for(const id of ['chart','room-chart','humidity-chart']){
    assert.equal((curve(f,id).d.match(/M/g)||[]).length,2);
    assert.equal(chartSVG(f,id).children.filter(node=>node.tag==='circle').length,2);
  }
});

test('axis limits redraw cached observations independently and reset to auto',async()=>{
  const f=fixture();await flush();
  const requests=f.requests.length, humidity=chartSVG(f,'humidity-chart');
  f.elements.get('room-min').value='10';f.elements.get('room-min').input();
  f.elements.get('room-max').value='30';f.elements.get('room-max').input();
  assert.equal(axisLabels(f,'room-chart')[0],'10.0');
  assert.equal(axisLabels(f,'room-chart')[4],'30.0');
  assert.equal(chartSVG(f,'humidity-chart'),humidity);
  assert.equal(f.requests.length,requests,'axis edits must not fetch history');
  assert.equal(curve(f,'room-chart')['clip-path'],'url(#room-plot)');
  f.elements.get('room-auto').click();
  assert.equal(f.elements.get('room-min').value,'');
  assert.equal(f.elements.get('room-max').value,'');
  assert.deepEqual(axisLabels(f,'room-chart'),['17.0','17.8','18.5','19.3','20.0']);
});

test('invalid axis bounds keep the previous chart and report an accessible error',async()=>{
  const f=fixture();await flush();
  f.elements.get('water-min').value='25';f.elements.get('water-min').input();
  const previous=chartSVG(f);
  for(const maximum of ['20','25','Infinity','invalid']){
    f.elements.get('water-max').value=maximum;f.elements.get('water-max').input();
    assert.equal(chartSVG(f),previous);
    assert.equal(f.elements.get('water-min')['aria-invalid'],'true');
    assert.match(f.elements.get('water-axis-error').textContent,/finite limits/);
  }
  f.elements.get('water-auto').click();
  assert.equal(f.elements.get('water-axis-error').textContent,'');
  assert.equal(f.elements.get('water-min')['aria-invalid'],'false');
});

test('one-sided bounds remain usable outside the observed range and survive refresh',async()=>{
  const f=fixture();await flush();
  f.elements.get('humidity-max').value='5';f.elements.get('humidity-max').input();
  assert.equal(axisLabels(f,'humidity-chart')[4],'5.0');
  assert.ok(Number(axisLabels(f,'humidity-chart')[0])<5);
  f.timers[1]();await flush();
  assert.equal(axisLabels(f,'humidity-chart')[4],'5.0');
  assert.equal(f.elements.get('humidity-max').value,'5');
});

test('time range changes affect only the selected chart',async()=>{
  const f=fixture();await flush();const initial=f.requests.length;
  f.elements.get('room-range').value='168';await f.elements.get('room-range').change();await flush();
  const requests=f.requests.slice(initial);assert.equal(requests.length,1);
  const query=new URLSearchParams(requests[0].url.split('?')[1]);
  assert.equal(query.get('metric'),'room_temperature_c');
  assert.equal(new Date(query.get('to'))-new Date(query.get('from')),168*3600000);
  assert.equal(query.get('resolution'),'auto');
});

test('empty, null, constant and isolated histories render without invalid coordinates',async()=>{
  for(const values of [[],[null,null],[18,18],[null,18,null]]){
    const f=fixture({historyPoints:values.map((value,i)=>({time:new Date(Date.now()-(4-i)*60000),value}))});await flush();
    if(!values.some(Number.isFinite)){
      for(const id of ['chart','room-chart','humidity-chart'])assert.match(f.elements.get(id).textContent,/measurements arrive/);
    }else{
      for(const id of ['chart','room-chart','humidity-chart'])assert.doesNotMatch(curve(f,id).d,/NaN|Infinity/);
    }
  }
});

test('one unavailable history does not hide other charts',async()=>{
  const f=fixture({historyFailure:'room_temperature_c'});await flush();
  assert.match(f.elements.get('room-chart').textContent,/temporarily unavailable/);
  assert.ok(curve(f));assert.ok(curve(f,'humidity-chart'));
});

test('missing time buckets break the line even without explicit null points',async()=>{
  const f=fixture({historyPoints:[{time:new Date(Date.now()-600000),value:18},{time:new Date(Date.now()-60000),value:19}]});await flush();
  assert.equal((curve(f).d.match(/M/g)||[]).length,2);
});

test('a late history response cannot overwrite a newer time range',async()=>{
  const pending=[];
  const f=fixture({historyResponse:url=>new Promise(resolve=>pending.push({url,resolve}))});
  f.elements.get('range').value='1';f.elements.get('range').change();
  const response=value=>({ok:true,status:200,json:async()=>({resolution:'1m',points:[{time:new Date(Date.now()-60000),value}]})});
  pending[3].resolve(response(30));await flush();
  assert.equal(axisLabels(f)[0],'29.0');
  pending[0].resolve(response(10));pending[1].resolve(response(18));pending[2].resolve(response(50));await flush();
  assert.equal(axisLabels(f)[0],'29.0');
});

test('browser-reported invalid numeric input is rejected until corrected',async()=>{
  const f=fixture();await flush();const previous=chartSVG(f);
  f.elements.get('water-min').validity={badInput:true};f.elements.get('water-min').input();
  assert.equal(chartSVG(f),previous);
  assert.equal(f.elements.get('water-min')['aria-invalid'],'true');
  f.elements.get('water-min').validity={badInput:false};f.elements.get('water-auto').click();
  assert.equal(f.elements.get('water-axis-error').textContent,'');
});

test('embedded page supplies every dashboard element with unique IDs',async()=>{
  const f=fixture();await flush();
  const html=fs.readFileSync(path.join(__dirname,'../internal/dashboard/assets/index.html'),'utf8');
  const ids=[...html.matchAll(/\bid="([^"]+)"/g)].map(match=>match[1]);
  assert.equal(new Set(ids).size,ids.length);
  for(const id of f.elements.keys())assert.ok(ids.includes(id),`Missing element: ${id}`);
});
