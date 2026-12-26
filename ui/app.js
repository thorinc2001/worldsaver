'use strict';
const app = document.getElementById('app'), layer = document.getElementById('layer'), toastEl = document.getElementById('toast');
let S = null, apps = null, backups = [], picked = new Set(), pickedBackups = new Set(), filter = 'all', query = '', redraw = () => { };

function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else if (k in e && k !== 'list') e[k] = v; else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat().filter(x => x !== null && x !== undefined && x !== false));
  return e;
}
const btn = (label, onclick, cls = '', more = {}) => h('button', { type: 'button', class: 'btn ' + cls, onclick, ...more }, label);
async function api(path, body) {
  const r = await fetch('/api/' + path, body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const j = await r.json().catch(() => ({ error: 'World Saver stopped answering. Close it and open it again.' }));
  if (!r.ok) throw new Error(j.error);
  return j;
}
let toastT;
function toast(msg, bad) { toastEl.textContent = msg; toastEl.className = 'show ' + (bad ? 'bad' : ''); clearTimeout(toastT); toastT = setTimeout(() => toastEl.className = '', bad ? 8000 : 4000); }
const run = f => async (...a) => { try { await f(...a); } catch (e) { toast(e.message, true); } };

const plural = (n, one, many) => `${n} ${n === 1 ? one : many || one + 's'}`;
const size = b => b >= 1e9 ? (b / 1e9).toFixed(1) + ' GB' : b >= 1e6 ? Math.round(b / 1e6) + ' MB' : Math.max(1, Math.round(b / 1e3)) + ' KB';
const when = ms => new Date(ms).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
function ago(ms) {
  const m = (Date.now() - ms) / 60000;
  if (m < 1) return 'just now'; if (m < 60) return plural(Math.floor(m), 'minute') + ' ago';
  if (m < 1440) return plural(Math.floor(m / 60), 'hour') + ' ago'; if (m < 43200) return plural(Math.floor(m / 1440), 'day') + ' ago';
  return new Date(ms).toLocaleDateString([], { dateStyle: 'medium' });
}
function picture(url, seed) {
  if (!url) return thumb(seed);
  const i = h('img', { alt: '', src: url });
  i.onload = () => { if (i.naturalWidth > 72) i.className = 'photo'; };
  i.onerror = () => i.replaceWith(thumb(seed));
  return i;
}
const modeLine = w => [w.hardcore ? 'Hardcore' : w.mode && w.mode + ' Mode', w.version && 'Version: ' + w.version].filter(Boolean).join(', ');

async function refresh() { S = await api('state'); const ids = new Set(S.worlds.map(w => w.id)); picked = new Set([...picked].filter(i => ids.has(i))); }
function show(view, home) { Sky.show(!!home); app.replaceChildren(view); }

// ------------------------------------------------------------ title screen
function home() {
  redraw = home;
  const java = S.worlds.filter(w => w.edition === 'java').length, bed = S.worlds.filter(w => w.edition === 'bedrock').length;
  const bedPlaces = S.places.some(p => p.edition === 'bedrock' && !p.custom), bedApps = (apps || []).filter(a => a.edition === 'bedrock');
  const slot = (kind, name, found, detail, n) => h('div', { class: 'slot' + (found || n ? '' : ' none') }, mark(kind),
    h('div', {}, h('div', {}, name), h('div', { class: 'sub' }, found || n ? [plural(n, 'world'), detail].filter(Boolean).join(' · ') : 'Not found on this PC')));
  const jv = S.javaVersions, extra = S.places.filter(p => p.edition === 'java' && p.exists && !p.custom).length - 1;
  const last = S.runs.find(r => r.trigger === 'scheduled'), sch = S.settings.schedule;
  let auto = '';
  if (sch.enabled && !S.scheduleActive) auto = h('span', { class: 'bad' }, 'Automatic backups are missing from Windows. Open them and save again.');
  else if (sch.enabled) {
    const failed = last && (last.error || last.items.some(i => i.status === 'failed'));
    auto = !last ? 'Automatic backups are on.' : failed ? h('span', { class: 'bad' }, `The automatic backup ${ago(last.time)} had a problem.`) : `Last automatic backup check: ${ago(last.time)}`;
  }
  show(h('div', { class: 'home' },
    h('div', {}, h('h1', { class: 'logo' }, 'World Saver'), h('p', { class: 'tag' }, 'Every world, safe and sound.')),
    h('div', { class: 'found' },
      slot('java', 'Java Edition', S.javaFound || jv.length, jv.length ? jv[0] + (jv.length > 1 ? ` and ${jv.length - 1} more` : '') : extra > 0 ? plural(extra, 'modded setup') : '', java),
      slot('bedrock', 'Bedrock Edition', bedPlaces || bedApps.length, bedApps.length ? 'App ' + bedApps[0].version : '', bed)),
    h('div', { class: 'menu' },
      btn('Back Up Worlds', () => backupScreen(), 'wide'), btn('Restore Worlds', run(restoreScreen), 'wide'),
      btn('Automatic Backups', () => autoScreen()), btn('Settings', () => settingsScreen())),
    h('p', { class: 'tag', style: 'margin:0;min-height:1.4em' }, auto),
    h('div', { class: 'foot' }, h('span', {}, 'World Saver ' + S.version), h('span', {}, 'Not an official Minecraft product'))), true);
}

// ------------------------------------------------------------ back up
function screen(title, tools, body, bottom) {
  return h('div', { class: 'screen' }, h('header', { class: 'top' }, h('h1', {}, title), tools), h('div', { class: 'body' }, h('div', { class: 'col' }, body)), h('footer', { class: 'bottom' }, bottom));
}
function filterBar(redo, count) {
  const tab = (id, label) => btn(`${label} (${count(id)})`, () => { filter = id; redo(); }, 'small', { 'aria-pressed': String(filter === id) });
  return h('div', { class: 'tools' }, tab('all', 'All'), tab('java', 'Java'), tab('bedrock', 'Bedrock'));
}
const matches = w => (filter === 'all' || w.edition === filter) && (!query || w.name.toLowerCase().includes(query.toLowerCase()));

function backupScreen() {
  redraw = backupScreen;
  const search = h('input', { class: 'field', type: 'search', placeholder: 'Search worlds', 'aria-label': 'Search worlds', value: query, oninput: e => { query = e.target.value; list(); } });
  const holder = h('div'), bar = h('div'), foot = h('div', { style: 'display:contents' });
  function list() {
    const ws = S.worlds.filter(matches);
    bar.replaceChildren(h('div', { class: 'tools' }, search, filterBar(list, id => S.worlds.filter(w => id === 'all' || w.edition === id).length)));
    if (document.activeElement !== search && query) search.focus();
    holder.replaceChildren(...(ws.length ? ws.map(row) : [h('div', { class: 'empty' }, S.worlds.length ? 'No world matches.' :
      [h('p', {}, 'No worlds were found on this PC yet.'), h('p', { class: 'dim' }, 'Worlds kept somewhere unusual, like a server folder, can be added in Settings.'), btn('Open Settings', () => settingsScreen())])]));
    const n = picked.size;
    foot.replaceChildren(
      btn(n ? `Back Up Selected (${n})` : 'Back Up Selected', run(() => startBackup({ ids: [...picked] })), 'go', { disabled: !n }),
      btn(`Back Up All (${S.worlds.length})`, run(() => startBackup({ all: true })), 'go', { disabled: !S.worlds.length }),
      btn('Scan Again', run(async () => { await refresh(); list(); toast(plural(S.worlds.length, 'world') + ' found'); })), btn('Back', () => home()));
  }
  function row(w) {
    const status = w.inUse ? [h('div', { class: 'warn' }, 'Open in Minecraft'), h('div', { class: 'sub' }, 'Quit the world first')]
      : !w.backups ? h('div', { class: 'warn' }, 'Never backed up')
        : [h('div', { class: w.changed ? 'warn' : 'good' }, w.changed ? 'Played since backup' : 'Backed up'), h('div', { class: 'sub' }, ago(w.lastBackup))];
    const e = h('button', { type: 'button', role: 'checkbox', 'aria-checked': String(picked.has(w.id)), class: 'row' + (picked.has(w.id) ? ' on' : ''),
      onclick: () => { picked.has(w.id) ? picked.delete(w.id) : picked.add(w.id); const k = holder.parentNode.parentNode.scrollTop; list(); holder.parentNode.parentNode.scrollTop = k; holder.querySelector(`[data-id="${w.id}"]`).focus(); } },
      h('span', { class: 'box' }), picture(w.icon && '/api/icon/' + w.id, w.key),
      h('span', {}, h('div', { class: 'name' }, w.name), h('div', { class: 'sub' }, `${w.source} · ${w.folder} · ${when(w.lastPlayed)}`), h('div', { class: 'sub' }, [modeLine(w), size(w.size)].filter(Boolean).join(' · '))),
      h('span', { class: 'side' }, status));
    e.dataset.id = w.id; return e;
  }
  show(screen('Which worlds do you want to back up?', bar, holder, foot)); list();
}
async function startBackup(body) { await api('backup', body); progress('Backing Up Worlds', () => { picked.clear(); }); }

// ------------------------------------------------------------ progress
function dialog(title, ...kids) {
  const d = h('div', { class: 'dialog', role: 'dialog', 'aria-modal': 'true', 'aria-label': title, tabIndex: -1 }, h('h2', {}, title), ...kids);
  layer.replaceChildren(h('div', { class: 'veil' }, d)); app.inert = true;
  (d.querySelector('button') || d).focus(); return d;
}
function closeDialog() { layer.replaceChildren(); app.inert = false; }
addEventListener('keydown', e => { if (e.key === 'Escape') { const b = layer.querySelector('[data-esc]'); if (b) b.click(); else if (!layer.firstChild && S && redraw !== home) home(); } });

function progress(title, after) {
  const cur = h('p', { style: 'text-align:center' }, 'Getting ready…'), fill = h('i'), stop = btn('Stop', run(async () => { stop.disabled = true; await api('cancel', {}); }));
  dialog(title, cur, h('div', { class: 'bar', role: 'progressbar' }, fill), h('div', { class: 'choices' }, stop));
  const tick = async () => {
    let j; try { j = await api('job'); } catch (e) { cur.textContent = e.message; return; }
    fill.style.width = j.percent + '%';
    if (j.state === 'running') { if (j.current) cur.textContent = j.count > 1 ? `${j.current} (${j.index} of ${j.count})` : j.current; setTimeout(tick, 200); return; }
    if (after) after(j);
    await run(refresh)(); redraw();
    const num = st => j.items.filter(i => i.status === st).length, ok = num('ok'), skipped = num('skipped'), bad = num('failed'), back = j.kind === 'backup';
    const head = j.stopped ? 'Stopped' : bad ? (ok ? 'Finished with problems' : 'It didn’t work') : back ? 'Worlds Saved!' : !ok ? 'Nothing to Restore' : ok > 1 ? 'Worlds Restored!' : 'World Restored!';
    const restart = 'If Minecraft is open, restart it to see ';
    const text = back ? (ok ? `${plural(ok, 'world')} backed up and checked.` : 'No worlds were backed up.')
      : !ok ? 'Nothing on this PC was changed.' : ok === 1 ? `“${j.items.find(i => i.status === 'ok').name}” is ready to play. ${restart}the world.` : `${ok} worlds are ready to play. ${restart}them.`;
    const word = { ok: ['good', back ? 'Saved ' : 'Restored '], skipped: ['dim', 'Skipped '], failed: ['bad', 'Failed '] };
    dialog(head, h('p', { style: 'text-align:center' }, text),
      j.items.length > 1 || bad || skipped ? h('div', { class: 'results' }, j.items.map(i => h('div', {}, h('span', { class: word[i.status][0] }, word[i.status][1]), i.name, i.message && h('div', { class: 'dim' }, i.message)))) : null,
      h('div', { class: 'choices' }, btn('Done', closeDialog, '', { 'data-esc': '1' })));
  };
  tick();
}

// ------------------------------------------------------------ restore
async function chooseBackupFolder() {
  const { path } = await api('pick-folder', { title: 'Choose the folder with your World Saver backups', start: S.settings.backupDir });
  if (!path) return false;
  await api('settings', { settings: { ...S.settings, backupDir: path } }); await refresh(); return true;
}
const destsFor = b => S.places.filter(p => p.edition === b.edition && p.target);
const homeFor = b => { const d = destsFor(b); return d.find(p => p.label === b.source) || d[0]; };
const placeLabel = p => p.label + (p.custom ? ' (added folder)' : '');
// Worlds saved before a restore are the ones the player chose to replace, so they are not the first choice.
const newest = g => g.find(b => b.trigger !== 'before-restore') || g[0];

async function restoreScreen() {
  redraw = run(restoreScreen);
  backups = await api('backups');
  const groups = new Map(); backups.forEach(b => groups.has(b.key) ? groups.get(b.key).push(b) : groups.set(b.key, [b]));
  pickedBackups = new Set([...pickedBackups].filter(k => groups.has(k)));
  const all = [...groups.values()], holder = h('div'), bar = h('div'), foot = h('div', { style: 'display:contents' });
  const buttons = () => {
    const n = pickedBackups.size;
    foot.replaceChildren(
      btn(n ? `Restore Selected (${n})` : 'Restore Selected', run(() => confirmRestore(all.filter(g => pickedBackups.has(g[0].key)).map(newest))), 'go', { disabled: !n }),
      btn(`Restore All (${all.length})`, run(() => confirmRestore(all.map(newest))), 'go', { disabled: !all.length }),
      btn('Choose Backup Folder', run(async () => { if (await chooseBackupFolder()) await restoreScreen(); })), btn('Back', home));
  };
  const row = g => {
    const b = newest(g), on = () => pickedBackups.has(b.key);
    const e = h('button', { type: 'button', role: 'checkbox', 'aria-checked': String(on()), class: 'row' + (on() ? ' on' : ''),
      onclick: () => { on() ? pickedBackups.delete(b.key) : pickedBackups.add(b.key); e.setAttribute('aria-checked', String(on())); e.classList.toggle('on', on()); buttons(); } },
      h('span', { class: 'box' }), picture(b.icon && '/api/backup-icon/' + b.id, b.key),
      h('span', {}, h('div', { class: 'name' }, b.name), h('div', { class: 'sub' }, `${b.source} · ${b.folder}`), h('div', { class: 'sub' }, modeLine(b))),
      h('span', { class: 'side' }, h('div', {}, 'Backed up'), h('div', { class: 'sub' }, ago(b.created))));
    return h('div', { class: 'pair' }, e, btn(plural(g.length, 'backup') + '…', () => versionScreen(g), 'small', { title: 'Pick an older backup, restore somewhere else, or delete', 'aria-label': `${plural(g.length, 'backup')} of ${b.name}` }));
  };
  const list = () => {
    const gs = all.filter(g => matches(g[0]));
    bar.replaceChildren(filterBar(list, id => all.filter(g => id === 'all' || g[0].edition === id).length));
    holder.replaceChildren(...(gs.length ? gs.map(row) :
      [h('div', { class: 'empty' }, all.length ? 'No backups for this edition.' : [h('p', {}, 'There are no backups in this folder yet.'), h('p', { class: 'dim pathtext' }, S.settings.backupDir),
        h('p', {}, 'Moving to a new PC? Copy your backup folder over, or plug in the drive it’s on, then choose it here.')])]));
  };
  query = '';
  show(screen('Which worlds do you want to restore?', bar, holder, foot)); list(); buttons();
}
async function startRestore(items, mode) {
  await api('restore', { items, mode });
  progress(items.length > 1 ? 'Restoring Worlds' : 'Restoring World', () => { pickedBackups.clear(); });
}
// Shows where every world will go, and asks once about the ones that are already on this PC.
async function confirmRestore(bs) {
  await refresh();
  const items = bs.map(b => ({ id: b.id, dest: (homeFor(b) || { id: '' }).id }));
  const taken = new Set((await api('restore-check', { items })).exists), n = taken.size, one = bs.length === 1;
  const go = (label, mode, cls) => btn(label, run(() => startRestore(items, mode)), cls);
  dialog(one ? `Restore “${bs[0].name}”?` : `Restore ${bs.length} worlds?`,
    h('div', { class: 'results', style: 'max-height:200px' }, bs.map(b => {
      const p = homeFor(b);
      return h('div', {}, b.name, taken.has(b.id) && h('span', { class: 'warn' }, ' (already on this PC)'),
        h('div', { class: p ? 'dim' : 'bad' }, p ? `Backup from ${when(b.created)}, to ${placeLabel(p)}` : 'Can’t be restored yet: open Minecraft once on this PC first'));
    })),
    n ? h('p', {}, one ? 'This world is already on this PC.' : `${n} of these ${n === 1 ? 'is' : 'are'} already on this PC. What should happen to ${n === 1 ? 'it' : 'them'}?`,
      h('span', { class: 'dim' }, ' Worlds you replace are backed up first.')) : null,
    h('div', { class: 'choices' },
      n ? [go('Keep both', 'copy', 'go'), n < bs.length && go(`Skip ${n === 1 ? 'it' : 'them'}, restore the rest`, 'skip'), go(`Replace ${n === 1 ? 'the world' : 'the worlds'} on this PC`, 'replace', 'danger')]
        : go(one ? 'Restore World' : 'Restore Worlds', 'copy', 'go'),
      btn('Cancel', closeDialog, '', { 'data-esc': '1' })));
}
function versionScreen(g) {
  redraw = run(restoreScreen);
  let sel = g[0], busy = false;
  const dests = destsFor(g[0]), from = homeFor(g[0]);
  const dest = h('select', { class: 'field', id: 'dest' }, dests.map(p => h('option', { value: p.id, selected: p === from }, placeLabel(p))));
  const holder = h('div'), kind = { manual: 'Made by you', scheduled: 'Automatic', 'before-restore': 'Saved before a restore' };
  const go = btn('Restore This Backup', run(async () => {
    if (busy) return; busy = true;
    try {
      const items = [{ id: sel.id, dest: dest.value }];
      const { exists } = await api('restore-check', { items });
      if (!exists.length) return await startRestore(items, 'copy');
      dialog(`“${sel.name}” is already on this PC`, h('p', {}, `You picked the backup from ${when(sel.created)}.`),
        h('div', { class: 'choices' },
          btn('Keep both worlds', run(() => startRestore(items, 'copy')), 'go'),
          btn('Replace the world on this PC', run(() => startRestore(items, 'replace')), 'danger'),
          btn('Cancel', closeDialog, '', { 'data-esc': '1' })),
        h('p', { class: 'dim' }, 'If you replace it, the world that’s there now is backed up first.'));
    } finally { busy = false; }
  }), 'go', { disabled: !dests.length });
  const del = btn('Delete Backup', () => dialog('Delete this backup?', h('p', {}, `“${sel.name}” from ${when(sel.created)} will be deleted for good. The world on this PC isn’t touched.`),
    h('div', { class: 'choices' }, btn('Delete', run(async () => { await api('delete-backup', { id: sel.id }); closeDialog(); await refresh(); await restoreScreen(); toast('Backup deleted'); }), 'danger'), btn('Cancel', closeDialog, '', { 'data-esc': '1' }))));
  const list = () => holder.replaceChildren(...g.map(b => h('button', { type: 'button', role: 'radio', 'aria-checked': String(b === sel), class: 'ver' + (b === sel ? ' on' : ''), onclick: () => { sel = b; list(); holder.querySelector('.on').focus(); } },
    h('span', { class: 'grow' }, h('div', {}, when(b.created)), h('div', { class: 'sub' }, `${kind[b.trigger] || b.trigger} · last played ${when(b.lastPlayed)}`)), h('span', { class: 'dim' }, size(b.size)))));
  show(screen('Pick a backup', null, [
    h('div', { class: 'hero' }, picture(g[0].icon && '/api/backup-icon/' + g[0].id, g[0].key), h('div', {}, h('div', { class: 'name' }, g[0].name), h('div', { class: 'dim' }, modeLine(g[0])), h('div', { class: 'dim' }, `${g[0].source} · ${g[0].folder}`))),
    h('div', { class: 'panel', role: 'radiogroup', 'aria-label': 'Backups' }, holder),
    h('div', { class: 'panel' }, dests.length ? h('div', { class: 'line' }, h('label', { htmlFor: 'dest' }, 'Restore to'), dest)
      : [h('p', { class: 'warn' }, 'Bedrock Edition has no save folder on this PC yet.'), h('p', {}, 'Install Minecraft for Windows, open it once and sign in. Then come back and choose Scan Again.'), h('div', {}, btn('Scan Again', run(async () => { await refresh(); versionScreen(g); })))]),
  ], [go, del, btn('Back', run(restoreScreen))])); list();
}

// ------------------------------------------------------------ automatic
function autoScreen() {
  redraw = autoScreen;
  const s = structuredClone(S.settings.schedule), holder = h('div');
  const pick = (cur, val, label, set) => btn(label, () => { set(val); draw(); }, 'small', { 'aria-pressed': String(cur === val) });
  const save = btn('Save', run(async () => {
    save.disabled = true;
    try { await api('schedule', { schedule: s }); } finally { save.disabled = false; }
    await refresh(); toast(s.enabled ? 'Automatic backups are on' : 'Automatic backups are off'); home();
  }), 'go');
  function draw() {
    const days = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
    const time = h('input', { class: 'field', type: 'time', id: 'time', value: s.time, onchange: e => s.time = e.target.value });
    const chosen = new Set(s.worlds);
    const p = [h('div', { class: 'panel' }, h('div', { class: 'line' }, pick(s.enabled, true, 'On', v => s.enabled = v), pick(s.enabled, false, 'Off', v => s.enabled = v), h('span', {}, s.enabled ? 'Windows will back up your worlds for you, even when World Saver is closed.' : 'Worlds are only backed up when you do it.')))];
    if (s.enabled) {
      p.push(h('div', { class: 'panel' }, h('h2', {}, 'How often'), h('div', { class: 'line' }, pick(s.every, 'hours', 'Every few hours', v => s.every = v), pick(s.every, 'daily', 'Every day', v => s.every = v), pick(s.every, 'weekly', 'Every week', v => s.every = v)),
        s.every === 'hours' ? h('div', { class: 'line' }, h('label', { htmlFor: 'hrs' }, 'Every'), h('select', { class: 'field', id: 'hrs', onchange: e => s.hours = +e.target.value }, [1, 2, 3, 4, 6, 8, 12].map(n => h('option', { value: n, selected: n === s.hours }, plural(n, 'hour')))))
          : h('div', { class: 'line' }, s.every === 'weekly' ? [h('label', { htmlFor: 'day' }, 'On'), h('select', { class: 'field', id: 'day', onchange: e => s.day = e.target.value }, days.map(d => h('option', { value: d, selected: d === s.day }, d)))] : null, h('label', { htmlFor: 'time' }, 'At'), time),
        h('p', { class: 'dim', style: 'margin-top:10px' }, 'If the PC is off then, the backup runs soon after you turn it on. If you’re playing, it waits up to 3 hours for you to quit the world. Worlds that haven’t changed are skipped.')));
      p.push(h('div', { class: 'panel' }, h('h2', {}, 'Which worlds'), h('div', { class: 'line' }, pick(s.all, true, 'All worlds', v => s.all = v), pick(s.all, false, 'Only some', v => s.all = v), s.all ? h('span', { class: 'dim' }, 'New worlds are included too.') : null),
        s.all ? null : h('div', { style: 'margin-top:10px' }, S.worlds.map(w => h('button', { type: 'button', role: 'checkbox', 'aria-checked': String(chosen.has(w.key)), class: 'ver' + (chosen.has(w.key) ? ' on' : ''), onclick: () => { s.worlds = chosen.has(w.key) ? s.worlds.filter(k => k !== w.key) : [...s.worlds, w.key]; draw(); } }, h('span', { class: 'box' }), h('span', { class: 'grow' }, h('div', { class: 'name' }, w.name), h('div', { class: 'sub' }, w.source)))))));
      if (!S.installed) p.push(h('p', { class: 'dim', style: 'padding:0 4px 12px' }, 'Saving also installs World Saver on this PC, so Windows can always find it.'));
    }
    const runs = S.runs.slice(0, 8), word = { ok: 'saved', unchanged: 'unchanged', failed: 'failed' };
    if (runs.length) p.push(h('div', { class: 'panel' }, h('h2', {}, 'Recent backups'), h('div', { class: 'runs' }, runs.map(r => {
      const n = {}; r.items.forEach(i => n[i.status] = (n[i.status] || 0) + 1); const bad = r.items.filter(i => i.status === 'failed');
      return h('div', {}, h('div', {}, `${when(r.time)} · ${r.trigger === 'scheduled' ? 'Automatic' : 'By you'}`), h('div', { class: r.error || bad.length ? 'bad' : 'dim' }, r.error || Object.entries(n).map(([k, v]) => `${v} ${word[k]}`).join(', ') || 'No worlds to back up'), bad.map(b => h('div', { class: 'dim' }, `${b.name}: ${b.message}`)));
    }))));
    holder.replaceChildren(...p);
  }
  show(screen('Automatic Backups', null, holder, [save, btn('Back', home)])); draw();
}

// ------------------------------------------------------------ settings
function settingsScreen() {
  redraw = settingsScreen;
  const s = S.settings;
  const put = async (patch, msg) => { await api('settings', { settings: { ...s, ...patch } }); await refresh(); settingsScreen(); toast(msg || 'Saved'); };
  const dir = h('input', { class: 'field grow', id: 'dir', value: s.backupDir, spellcheck: false, onchange: run(e => put({ backupDir: e.target.value })) });
  const customs = S.places.filter(p => p.custom);
  show(screen('Settings', null, [
    h('div', { class: 'panel' }, h('h2', {}, h('label', { htmlFor: 'dir' }, 'Backup folder')),
      h('p', { class: 'dim' }, `${plural(S.backupCount, 'backup')} here, ${size(S.backupBytes)}. A different drive or a cloud folder also protects you if this PC breaks.`),
      h('div', { class: 'line' }, dir, btn('Choose…', run(async () => { const { path } = await api('pick-folder', { title: 'Choose where World Saver keeps backups', start: s.backupDir }); if (path) await put({ backupDir: path }); }), 'small'), btn('Open', run(() => api('open-backups', {})), 'small'))),
    h('div', { class: 'panel' }, h('h2', {}, h('label', { htmlFor: 'keep' }, 'Automatic backups to keep')),
      h('div', { class: 'line' }, h('select', { class: 'field', id: 'keep', onchange: run(e => put({ keep: +e.target.value })) }, [...new Set([3, 5, 10, 20, 50, 100, s.keep])].filter(n => n > 0).sort((a, b) => a - b).map(n => h('option', { value: n, selected: n === s.keep }, 'Newest ' + n)), h('option', { value: 0, selected: s.keep === 0 }, 'All of them')), h('span', { class: 'dim' }, 'per world. Backups you make yourself are never removed.'))),
    h('div', { class: 'panel' }, h('h2', {}, 'More world folders'), h('p', { class: 'dim' }, 'The usual places, including popular mod launchers, are searched already. Add a folder for a server or a custom location.'),
      s.folders.map((f, i) => { const n = customs.filter(p => p.dir.toLowerCase().startsWith(f.toLowerCase())).reduce((a, p) => a + p.worlds, 0); return h('div', { class: 'line' }, h('span', { class: 'grow pathtext' }, f, ' ', h('span', { class: n ? 'dim' : 'warn' }, n ? `(${plural(n, 'world')})` : '(no worlds found)')), btn('Remove', run(() => put({ folders: s.folders.filter((_, k) => k !== i) }, 'Folder removed from the list')), 'small')); }),
      h('div', { class: 'line' }, btn('Add Folder…', run(async () => { const { path } = await api('pick-folder', { title: 'Choose a folder with Minecraft worlds' }); if (path && !s.folders.includes(path)) await put({ folders: [...s.folders, path] }); }), 'small'))),
    h('div', { class: 'panel' }, h('h2', {}, 'This app'),
      h('div', { class: 'line' }, btn(S.installed ? 'Reinstall' : 'Install on This PC', run(async () => { await api('install', {}); await refresh(); settingsScreen(); toast('Installed. Look for World Saver in the Start menu.'); }), 'small'), h('span', { class: 'dim grow' }, S.installed ? 'Installed. Remove it any time from Windows Settings > Apps.' : 'Adds World Saver to the Start menu and desktop.')),
      h('div', { class: 'line' }, btn('Copy App to Backup Folder', run(async () => { await api('copy-app', {}); toast('World Saver.exe is now next to your backups'); }), 'small'), h('span', { class: 'dim grow' }, 'Handy for a new PC: carry the backups and the app together.'))),
    h('p', { class: 'dim', style: 'padding:4px' }, 'Not an official Minecraft product. Not approved by or associated with Mojang or Microsoft.'),
  ], btn('Back', home)));
}

// ------------------------------------------------------------ start
(async () => {
  Sky.show(true);
  app.replaceChildren(h('div', { class: 'home' }, h('h1', { class: 'logo' }, 'World Saver'), h('p', { class: 'tag' }, 'Looking for worlds…')));
  try { await refresh(); home(); } catch (e) { app.replaceChildren(h('div', { class: 'home' }, h('p', { class: 'slot' }, e.message))); return; }
  setInterval(() => fetch('/api/job').catch(() => { }), 20000);
  apps = await api('apps').catch(() => []);
  if (redraw === home && !layer.firstChild) home();
})();
