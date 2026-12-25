/* Apply saved appearance before rendering; storage is optional. */
'use strict';
const dashboardPreferences = (() => {
  const choices = {theme:['system','light','dark'], temperatureUnit:['c','f']};
  const defaults = {theme:'system', temperatureUnit:'c'};
  const values = {};
  function save(name, value) {
    values[name] = choices[name].includes(value) ? value : defaults[name];
    if (name === 'theme') document.documentElement.setAttribute('data-theme', values.theme);
    try { window.localStorage.setItem(`axocare.${name}`, values[name]); } catch (_) {}
  }
  for (const name of Object.keys(choices)) {
    let stored;
    try { stored = window.localStorage.getItem(`axocare.${name}`); } catch (_) {}
    values[name] = choices[name].includes(stored) ? stored : defaults[name];
  }
  document.documentElement.setAttribute('data-theme', values.theme);
  return {get theme() { return values.theme; }, get temperatureUnit() { return values.temperatureUnit; }, save};
})();
