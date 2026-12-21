/* Axocare dashboard: bounded reads and explicit, finite camera demand. */
'use strict';
const el = id => document.getElementById(id);
let session = null, player = null, renewTimer = null, pollTimer = null, hardTimer = null, playing = false, starting = false, stopping = false;
const namedRules = {temperature_high:'High water temperature',temperature_low:'Low water temperature',water_unavailable:'Water sensor unavailable',shelly_unavailable:'Chiller telemetry unavailable',ambient_unavailable:'Ambient sensor unavailable',storage_failure:'Storage write failure',storage_pressure:'Storage pressure or data loss',clock_unavailable:'Clock synchronization unavailable'};
async function json(path, options = {}) {
  const response = await fetch(path, {cache:'no-store', credentials:'same-origin', ...options});
  if (!response.ok) throw new Error(response.status === 429 ? 'Request limit reached. Try again shortly.' : `Service unavailable (${response.status})`);
  return response.status === 204 ? null : response.json();
}
function badge(text, error) { el('connection').textContent = text; el('connection').classList.toggle('error', error); }
function reading(prefix, value) {
  const good = value && value.value !== null && Number.isFinite(value.value);
  el(`${prefix}-value`).textContent = good ? value.value.toFixed(1) : '—';
  const status = el(`${prefix}-status`);
  const age = value && value.age_s !== null ? `${Math.floor(value.age_s)}s ago` : 'Time unverified';
  status.textContent = !good ? 'No valid reading' : `${value.status === 'ok' ? 'Observed' : 'Stale · observed'} ${age}`;
  status.classList.toggle('stale', !value || value.status !== 'ok');
}
async function current() {
  try {
    const data = await json('/api/v1/current');
    const powerDisabled=data.power_monitoring_enabled===false;
    el('power-card').hidden=powerDisabled;el('readings-grid').classList.toggle('without-power',powerDisabled);
    reading('water', data.water_temperature_c); reading('room', data.room_temperature_c); reading('humidity', data.room_humidity_percent); reading('power', data.power_w);
    badge(data.installation_status === 'ok' ? 'Monitoring' : data.installation_status === 'starting' ? 'Starting' : 'Needs attention', data.installation_status === 'degraded');
    el('updated').textContent = `Last refresh ${new Date().toLocaleTimeString([], {hour:'2-digit', minute:'2-digit'})}`;
  } catch (_) {
    badge('Connection unavailable', true); el('updated').textContent = 'Refresh failed · readings may be stale';
    for (const name of ['water','room','humidity','power']) { el(`${name}-status`).textContent = 'Connection lost · last-known value'; el(`${name}-status`).classList.add('stale'); }
  }
}
function svgElement(tag, attrs = {}) { const node = document.createElementNS('http://www.w3.org/2000/svg',tag); for(const [key,value] of Object.entries(attrs)) node.setAttribute(key, String(value)); return node; }
async function history() {
  const chart = el('chart'); chart.textContent = 'Loading history…';
  try {
    const end = new Date(), start = new Date(end.getTime() - Number(el('range').value)*3600000);
    const q = new URLSearchParams({metric:'water_temperature_c',from:start.toISOString(),to:end.toISOString(),resolution:'auto'});
    const data = await json(`/api/v1/history?${q}`);
    const valid = data.points.filter(p => p.value !== null);
    if (!valid.length) { chart.textContent = 'History will appear as measurements arrive.'; el('history-caption').textContent = 'No valid observations in this range'; return; }
    const width = 620, height = 205, left = 40, top = 12, bottom = 24;
    const values = valid.map(p => p.value); const low = Math.floor(Math.min(...values,14)-.5), high = Math.ceil(Math.max(...values,20.5)+.5);
    const x = t => left + (new Date(t)-start)/(end-start)*(width-left-8), y = v => top + (high-v)/(high-low)*(height-top-bottom);
    const svg = svgElement('svg', {viewBox:`0 0 ${width} ${height}`, preserveAspectRatio:'none', role:'presentation'});
    for(let i=0;i<5;i++) { const v = low+(high-low)*i/4; svg.append(svgElement('line',{x1:left,x2:width,y1:y(v),y2:y(v),stroke:'#e7ece5'})); const text=svgElement('text',{x:left-9,y:y(v)+3,'text-anchor':'end'}); text.textContent=v.toFixed(1); svg.append(text); }
    for(const v of [14,20.5]) svg.append(svgElement('line',{x1:left,x2:width,y1:y(v),y2:y(v),stroke:'#b9c9b6','stroke-dasharray':'4 5'}));
    let d = '', continuing = false, last = null;
    const step = {raw:20000,'1m':120000,'15m':1800000,'1h':7200000,'1d':172800000}[data.resolution];
    for(const p of data.points) { if(p.value === null){continuing=false;continue;} const stamp=new Date(p.time).getTime(); if(last !== null && stamp-last>step) continuing=false; d += `${continuing?'L':'M'}${x(p.time).toFixed(2)},${y(p.value).toFixed(2)} `;continuing=true;last=stamp; }
    svg.append(svgElement('path',{d,fill:'none',stroke:'#49866a','stroke-width':2.2,'vector-effect':'non-scaling-stroke'}));
    for(const [date,align] of [[start,'start'],[end,'end']]){const label=svgElement('text',{x:align==='start'?left:width,y:height-3,'text-anchor':align});label.textContent=date.toLocaleString([], {month:'short',day:'numeric',hour:'2-digit',minute:'2-digit'});svg.append(label);}
    chart.replaceChildren(svg); el('history-caption').textContent = `${valid.length} observed points · ${data.resolution} resolution · gaps preserved`;
  } catch (_) { chart.textContent = 'History is temporarily unavailable.'; el('history-caption').textContent = 'Select a range to retry'; }
}
async function incidents() {
  try {
    const rows = await json('/api/v1/incidents?limit=10'), target = el('incidents'); target.replaceChildren();
    if (!rows.length) { const message = document.createElement('p'); message.textContent = 'No incidents recorded. Keeping watch as new readings arrive.'; target.append(message); }
    for(const item of rows) {
      const row = document.createElement('div'); row.className='incident-row';
      const name = document.createElement('span');name.textContent=namedRules[item.rule] || item.rule;
      const stamp = document.createElement('span');stamp.className='muted';stamp.textContent=new Date(item.resolved_at || item.opened_at).toLocaleString();
      const state = document.createElement('span');state.className=`badge${item.state==='firing'?' error':''}`;state.textContent=item.state==='firing'?'Active':'Recovered';
      row.append(name,stamp,state);target.append(row);
    }
  } catch (_) { el('incidents').textContent='Alerts are temporarily unavailable.'; }
}
async function stopCamera(message = 'Session ended. Start a new session to watch again.') {
  if(stopping)return;stopping=true;
  const hadSession = session; session=null; playing=false;starting=false;
  clearInterval(renewTimer);clearInterval(pollTimer);clearTimeout(hardTimer);
  if(player){player.destroy();player=null;}
  const video=el('video');video.pause();video.removeAttribute('src');video.load();video.style.display='none';
  el('camera-placeholder').style.display='flex';el('watch').textContent='Watch live ↗';el('watch').disabled=true;
  el('camera-message').textContent=message;el('camera-badge').textContent='On demand';
  if(hadSession) { try { await json('/api/v1/camera/session',{method:'DELETE'}); } catch (_) {} }
  stopping=false;el('watch').disabled=false;
}
async function startPlayback() {
  if(!session||playing||starting)return;starting=true;
  const video = el('video');
  try {
    if(video.canPlayType('application/vnd.apple.mpegurl')) video.src=session.playlist_url;
    else if(window.Hls && Hls.isSupported()) {
      player=new Hls({enableWorker:false,liveSyncDurationCount:2,maxBufferLength:12});player.loadSource(session.playlist_url);player.attachMedia(video);
      player.on(Hls.Events.ERROR, (_,data)=>{if(data.fatal)void stopCamera('Video interrupted. You can try again.');});
    } else { await stopCamera('This browser does not support live video.');return; }
    video.style.display='block';el('camera-placeholder').style.display='none';playing=true;starting=false;
    await video.play().catch(()=>{el('camera-message').textContent='Press play to view the live video.';});
  } catch (_) { await stopCamera('Unable to play live video.'); }
}
async function cameraStatus() {
  try {
    const status = await json('/api/v1/camera/status');
    if(!session)return;
    el('camera-badge').textContent=status.state;
    if(status.state==='budget_exhausted'){await stopCamera('The monthly video budget has been reached.');return;}
    if(status.state==='live'){await startPlayback();el('camera-message').textContent=`Ends at ${new Date(session.hard_expires_at).toLocaleTimeString()}`;}
    else {el('camera-message').textContent=status.state==='unavailable'?'Camera unavailable · reconnecting within your session':'Starting the camera…';if(playing)await stopCamera('Camera interrupted. Start again to retry.');}
  } catch (_) { if(session)await stopCamera('Camera connection unavailable.'); }
}
el('watch').addEventListener('click', async () => {
  if(stopping)return;
  if(session){await stopCamera();return;}
  el('watch').disabled=true;
  try {
    session=await json('/api/v1/camera/session',{method:'POST'});if(document.hidden){await stopCamera('Video stopped while this tab was hidden.');return;}el('watch').disabled=false;el('watch').textContent='Stop watching';
    hardTimer=setTimeout(()=>void stopCamera(),Math.max(0,new Date(session.hard_expires_at)-Date.now()));
    renewTimer=setInterval(async()=>{
      if(document.hidden||!session)return;
      // Allow initial startup; after playback starts, paused video does not renew demand.
      if(playing&&el('video').paused)return;
      try{const active=session.session_id;const renewed=await json('/api/v1/camera/session',{method:'PATCH'});if(session&&session.session_id===active)session=renewed;}catch(_){await stopCamera('Viewing lease ended. Start a new session to continue.');}
    },15000);
    pollTimer=setInterval(cameraStatus,2000);await cameraStatus();
  } catch(error){el('watch').disabled=false;el('camera-message').textContent=error.message;}
});
document.addEventListener('visibilitychange',()=>{if(document.hidden&&session)void stopCamera('Video stopped while this tab was hidden.');});
window.addEventListener('pagehide',()=>{if(session)fetch('/api/v1/camera/session',{method:'DELETE',credentials:'same-origin',keepalive:true}).catch(()=>{});});
el('range').addEventListener('change',history);
void current();void history();void incidents();
setInterval(()=>{void current();void incidents();},10000);
setInterval(()=>{if(!document.hidden)void history();},60000);
