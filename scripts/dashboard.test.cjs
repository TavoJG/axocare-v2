const {test}=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const path=require('node:path');

function fixture({powerEnabled=true,historyPoints,historyFailure,historyResponse,preferences={},storageBlocked=false}={}){
  const elements=new Map(), timers=[], requests=[], events=new Map();
  function element(tag='div') {return {tag,textContent:'',value:'24',children:[],style:{},disabled:false,paused:false,classList:{toggle(){},add(){}},setAttribute(key,value){this[key]=value;},replaceChildren(...nodes){this.children=nodes;},append(...nodes){this.children.push(...nodes);},addEventListener(name,callback){this[name]=callback;},pause(){this.paused=true;},load(){},removeAttribute(){},canPlayType(){return '';}};}
  const document={documentElement:element('html'),hidden:false,getElementById(id){if(!elements.has(id)){elements.set(id,element());if(id.endsWith('-min')||id.endsWith('-max'))elements.get(id).value='';}return elements.get(id);},createElement:element,createElementNS(_,tag){return element(tag);},addEventListener(name,callback){events.set(name,callback);}};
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
  const storage=new Map(Object.entries(preferences));
  const window={addEventListener(){},localStorage:{getItem(key){if(storageBlocked)throw Error('storage blocked');return storage.get(key)??null;},setItem(key,value){if(storageBlocked)throw Error('storage blocked');storage.set(key,value);}}};
  const context={document,window,fetch,URLSearchParams,Date,console,setInterval(callback){timers.push(callback);return timers.length;},clearInterval(){},setTimeout(){return 1;},clearTimeout(){}};
  vm.createContext(context);
  for(const file of ['preferences.js','app.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../internal/dashboard/assets',file),'utf8'),context);
  return {elements,document,timers,requests,events,storage,setOffline(){offline=true;}};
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

function changePreference(f,id,value){f.elements.get(id).value=value;f.elements.get(id).change();}

test('appearance defaults to system and saves explicit dark and light overrides',async()=>{
  const f=fixture();await flush();
  assert.equal(f.elements.get('theme').value,'system');
  assert.equal(f.document.documentElement['data-theme'],'system');
  for(const theme of ['dark','light','system']){
    changePreference(f,'theme',theme);
    assert.equal(f.document.documentElement['data-theme'],theme);
    assert.equal(f.storage.get('axocare.theme'),theme);
  }
});

test('stored preferences apply at startup and invalid values fall back to defaults',async()=>{
  const saved=fixture({preferences:{'axocare.theme':'dark','axocare.temperatureUnit':'f'}});await flush();
  assert.equal(saved.document.documentElement['data-theme'],'dark');
  assert.equal(saved.elements.get('temperature-unit').value,'f');
  assert.equal(saved.elements.get('water-value').textContent,'65.1');
  assert.equal(saved.elements.get('water-unit').textContent,'°F');
  const invalid=fixture({preferences:{'axocare.theme':'invalid','axocare.temperatureUnit':'kelvin'}});await flush();
  assert.equal(invalid.document.documentElement['data-theme'],'system');
  assert.equal(invalid.elements.get('temperature-unit').value,'c');
  assert.equal(invalid.elements.get('water-value').textContent,'18.4');
});

test('blocked browser storage does not prevent appearance or unit changes',async()=>{
  const f=fixture({storageBlocked:true});await flush();
  changePreference(f,'theme','dark');changePreference(f,'temperature-unit','f');
  assert.equal(f.document.documentElement['data-theme'],'dark');
  assert.equal(f.elements.get('room-value').textContent,'65.1');
  assert.equal(f.elements.get('connection').textContent,'Monitoring');
});

test('Fahrenheit converts current readings, history and alert labels without fetching',async()=>{
  const f=fixture();await flush();
  const requestCount=f.requests.length,humidity=chartSVG(f,'humidity-chart');
  changePreference(f,'temperature-unit','f');
  for(const prefix of ['water','room']){
    assert.equal(f.elements.get(`${prefix}-value`).textContent,'65.1');
    assert.equal(f.elements.get(`${prefix}-unit`).textContent,'°F');
    assert.equal(f.elements.get(`${prefix}-axis-unit`).textContent,'Vertical axis (°F)');
    assert.equal(f.elements.get(`${prefix}-history-unit`).textContent,'°F · Local time');
  }
  assert.equal(f.elements.get('humidity-value').textContent,'18.4');
  assert.equal(f.elements.get('power-value').textContent,'18.4');
  assert.equal(chartSVG(f,'humidity-chart'),humidity);
  assert.equal(axisLabels(f,'room-chart')[0],'63.0');
  assert.equal(axisLabels(f,'room-chart')[4],'67.0');
  assert.equal(f.elements.get('water-low-alert').textContent,'LOW ALERT < 57.2 °F');
  assert.equal(f.elements.get('water-high-alert').textContent,'HIGH ALERT > 68.9 °F');
  assert.equal(f.storage.get('axocare.temperatureUnit'),'f');
  assert.equal(f.requests.length,requestCount);
  assert.equal((curve(f,'room-chart').d.match(/M/g)||[]).length,2);
});

test('manual temperature limits convert both ways while humidity limits stay unchanged',async()=>{
  const f=fixture();await flush();
  f.elements.get('water-min').value='0';f.elements.get('water-max').value='100';
  f.elements.get('room-min').value='-40';f.elements.get('room-max').value='';
  f.elements.get('humidity-min').value='20';f.elements.get('humidity-max').value='80';
  changePreference(f,'temperature-unit','f');
  assert.equal(f.elements.get('water-min').value,'32');
  assert.equal(f.elements.get('water-max').value,'212');
  assert.equal(f.elements.get('room-min').value,'-40');
  assert.equal(f.elements.get('room-max').value,'');
  assert.equal(f.elements.get('humidity-min').value,'20');
  assert.equal(f.elements.get('humidity-max').value,'80');
  changePreference(f,'temperature-unit','c');
  assert.equal(f.elements.get('water-min').value,'0');
  assert.equal(f.elements.get('water-max').value,'100');
  assert.equal(f.elements.get('water-low-alert').textContent,'LOW ALERT < 14 °C');
  assert.equal(f.elements.get('room-value').textContent,'18.4');
});

test('unit changes preserve stale reading labels and survive history refreshes',async()=>{
  const f=fixture();await flush();
  changePreference(f,'temperature-unit','f');
  f.timers[1]();await flush();
  assert.equal(axisLabels(f,'room-chart')[0],'63.0');
  f.setOffline();f.timers[0]();await flush();
  changePreference(f,'temperature-unit','c');
  assert.equal(f.elements.get('water-value').textContent,'18.4');
  assert.match(f.elements.get('water-status').textContent,/Connection lost/);
  assert.equal(f.elements.get('connection').textContent,'Connection unavailable');
});

test('unit conversion preserves null buckets and invalid axis errors',async()=>{
  const f=fixture({historyPoints:[{time:new Date(Date.now()-60000),value:null}]});await flush();
  f.elements.get('room-min').value='25';f.elements.get('room-max').value='20';
  changePreference(f,'temperature-unit','f');
  assert.equal(f.elements.get('room-min').value,'77');
  assert.equal(f.elements.get('room-max').value,'68');
  assert.equal(f.elements.get('room-min')['aria-invalid'],'true');
  assert.match(f.elements.get('room-axis-error').textContent,/finite limits/);
  assert.match(f.elements.get('chart').textContent,/measurements arrive/);
});
