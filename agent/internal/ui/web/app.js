'use strict';
// LaptopLink Control Center. All text from the agent is inserted with textContent, never as HTML.

const PERM_INFO = {
  ping: 'Check the connection', status: 'Battery, load, uptime', unlock: 'Unlock the lock screen from the phone',
  power: 'Lock, suspend, shut down', media: 'Media keys, volume, audio devices', clipboard: 'Read and write the clipboard',
  notifications: 'Mirror laptop notifications', files: 'Browse and download files; send files and links',
  'files:write': 'Upload files into any allowed folder', commands: 'Run the saved commands', shell: 'Open a terminal',
  remote: 'See and control the laptop screen',
};
const PRESETS = {
  Basic: ['ping', 'status', 'media'],
  Standard: ['ping', 'status', 'unlock', 'power', 'media', 'clipboard', 'notifications', 'files'],
  Everything: Object.keys(PERM_INFO),
};

let TOKEN = '';
const WANT_TAB = (/[#&]tab=([a-z]+)/.exec(location.hash) || [])[1];
try {
  const m = /[#&]t=([0-9a-f]+)/.exec(location.hash);
  if (m) { sessionStorage.setItem('ll-token', m[1]); history.replaceState(null, '', location.pathname); }
  TOKEN = sessionStorage.getItem('ll-token') || '';
} catch (e) { /* storage blocked */ }

function $(sel, root) { return (root || document).querySelector(sel); }
function el(tag, props, ...kids) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k === 'class') n.className = v;
    else if (k === 'text') n.textContent = v;
    else if (k.startsWith('on')) n.addEventListener(k.slice(2), v);
    else if (v === true) n.setAttribute(k, '');
    else if (v !== false && v != null) n.setAttribute(k, v);
  }
  for (const kid of kids.flat()) if (kid != null) n.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
  return n;
}
function toast(msg) {
  const t = $('#toast'); t.textContent = msg; t.classList.add('show');
  clearTimeout(toast.h); toast.h = setTimeout(() => t.classList.remove('show'), 3200);
}
async function api(path, opts) {
  opts = opts || {};
  const headers = Object.assign({ Authorization: 'Bearer ' + TOKEN }, opts.headers || {});
  if (opts.json !== undefined) { headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(opts.json); }
  const res = await fetch(path, { method: opts.method || 'GET', headers, body: opts.body });
  if (res.status === 401) { showNoToken(); throw new Error('Not authorised'); }
  if (!res.ok) {
    let msg = res.statusText;
    try { const j = await res.json(); if (j.error) msg = j.error; } catch (e) { /* not json */ }
    throw new Error(msg);
  }
  return opts.raw ? res : res.json();
}
function showNoToken() {
  const b = $('#banner'); b.hidden = false;
  b.textContent = 'This page needs its access key. Open it with the "laptoplink" command or the LaptopLink app icon, not by typing the address.';
}
function fmtSize(n) { const u = ['B', 'KB', 'MB', 'GB']; let i = 0; while (n >= 1024 && i < 3) { n /= 1024; i++; } return (i ? n.toFixed(1) : n) + ' ' + u[i]; }
function ago(unix) {
  if (!unix) return 'never'; const s = Math.max(0, Date.now() / 1000 - unix);
  if (s < 90) return 'just now'; if (s < 5400) return Math.round(s / 60) + ' min ago';
  if (s < 129600) return Math.round(s / 3600) + ' h ago'; return Math.round(s / 86400) + ' days ago';
}
function permBoxes(selected, known, name) {
  const g = el('div', { class: 'grid' });
  for (const p of known) {
    g.append(el('label', { class: 'check' },
      el('input', { type: 'checkbox', name: name || 'perm', value: p, checked: selected.includes(p) }),
      el('span', {}, p, el('small', { text: PERM_INFO[p] || '' }))));
  }
  return g;
}
function checked(root) { return [...root.querySelectorAll('input[type=checkbox]')].filter(c => c.checked).map(c => c.value); }
function presetRow(root) {
  return el('div', { class: 'row small' }, el('span', { class: 'muted', text: 'Presets:' }),
    Object.entries(PRESETS).map(([name, list]) => el('button', { class: 'btn secondary', type: 'button', text: name, onclick: () => {
      root.querySelectorAll('input[type=checkbox]').forEach(c => { c.checked = list.includes(c.value); });
    } })));
}

let INFO = { known_permissions: Object.keys(PERM_INFO) };

// ---------- Devices ----------
async function renderDevices() {
  const root = $('#devices');
  let list, unlock, status;
  try { [list, unlock, status] = await Promise.all([api('/api/v1/devices'), api('/api/v1/unlock'), api('/api/v1/status')]); }
  catch (e) { root.replaceChildren(el('p', { class: 'muted', text: 'Cannot reach the agent: ' + e.message })); return; }
  $('#ver').textContent = 'v' + status.version;
  $('#summary').replaceChildren(
    el('span', { class: 'chip ' + (status.connected ? 'ok' : ''), text: status.connected + ' of ' + status.devices + ' phones online' }),
    el('span', { class: 'chip', text: status.listen }),
    el('span', { class: 'chip ' + (status.unlock_enabled ? 'ok' : 'bad'), text: 'Phone unlock ' + (status.unlock_enabled ? 'on' : 'off') }));

  const unlockCard = el('div', { class: 'card row between' },
    el('div', {}, el('h3', { text: 'Unlock the lock screen with a phone' }),
      el('div', { class: 'muted small', text: unlock.enabled ? 'On. A phone with a fingerprint can approve your lock screen.' : 'Off. The password prompt is used only.' })),
    el('button', { class: 'btn ' + (unlock.enabled ? 'secondary' : ''), text: unlock.enabled ? 'Turn off' : 'Turn on', onclick: async () => {
      try { await api('/api/v1/unlock', { method: 'POST', json: { enabled: !unlock.enabled } }); toast('Saved'); renderDevices(); } catch (e) { toast(e.message); }
    } }));

  const cards = list.filter(d => !d.revoked_at).map(d => deviceCard(d));
  const revoked = list.filter(d => d.revoked_at);
  root.replaceChildren(unlockCard,
    cards.length ? cards : el('div', { class: 'card muted', text: 'No phones are paired yet. Use "Pair a phone".' }),
    revoked.length ? el('p', { class: 'muted small', text: revoked.length + ' revoked device(s) hidden: ' + revoked.map(d => d.name).join(', ') }) : null);
}
function deviceCard(d) {
  const perms = el('div', {}, permBoxes(d.permissions, INFO.known_permissions));
  const card = el('div', { class: 'card' },
    el('div', { class: 'row between' },
      el('div', {}, el('h3', {}, el('span', { class: 'dot ' + (d.connected ? 'on' : '') }), d.name),
        el('div', { class: 'muted small', text: (d.connected ? 'Online now' : 'Offline, last seen ' + ago(d.last_seen_at)) + '  ·  paired ' + ago(d.created_at) + '  ·  id ' + d.id.slice(0, 8) })),
      el('div', { class: 'row' },
        el('button', { class: 'btn', text: 'Save access', onclick: async () => {
          try { await api('/api/v1/devices/' + d.id + '/perms', { method: 'POST', json: { permissions: checked(perms) } }); toast('Access saved'); renderDevices(); } catch (e) { toast(e.message); }
        } }),
        el('button', { class: 'btn danger', text: 'Revoke', onclick: async () => {
          if (!confirm('Revoke "' + d.name + '"? It is cut off immediately and must be paired again.')) return;
          try { await api('/api/v1/devices/' + d.id + '/revoke', { method: 'POST' }); toast('Revoked'); renderDevices(); } catch (e) { toast(e.message); }
        } }))),
    presetRow(perms), perms);
  return card;
}

// ---------- Pair ----------
let pairTimer = 0;
async function renderPair() {
  const root = $('#pair');
  const name = el('input', { type: 'text', value: 'My phone', 'aria-label': 'Phone name' });
  const permsWrap = el('div', {}, permBoxes(['ping', 'status', 'unlock', 'power', 'media', 'clipboard', 'notifications', 'files'], INFO.known_permissions));
  const result = el('div');
  const go = el('button', { class: 'btn', text: 'Create pairing code', onclick: async () => {
    clearInterval(pairTimer);
    try {
      const before = (await api('/api/v1/devices')).map(d => d.id);
      const p = await api('/api/v1/pair', { method: 'POST', json: { name: name.value.trim(), perms: checked(permsWrap) } });
      const img = await api('/api/qr?d=' + encodeURIComponent(p.payload), { raw: true });
      const url = URL.createObjectURL(await img.blob());
      const left = el('strong');
      const status = el('div', { class: 'muted', text: 'Waiting for the phone...' });
      result.replaceChildren(el('div', { class: 'card qrbox' },
        el('img', { src: url, alt: 'Pairing QR code' }),
        el('div', {}, el('h3', { text: 'Scan with the LaptopLink app' }),
          el('p', { class: 'muted', text: 'Open the app, tap "Pair with laptop" and scan. The code works once and expires in ' }, left),
          el('p', { class: 'small muted', text: 'Laptop name: ' + p.host + ':' + p.port }),
          el('p', { class: 'small muted', text: 'Fingerprint: ' + p.ca_fingerprint.slice(0, 16) + '...' }), status)));
      const end = p.expires_unix * 1000;
      const tick = async () => {
        const s = Math.round((end - Date.now()) / 1000);
        left.textContent = s > 0 ? Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0') : 'expired';
        if (s <= 0) { clearInterval(pairTimer); status.textContent = 'This code expired. Create a new one.'; return; }
        try {
          const now = await api('/api/v1/devices');
          const added = now.find(d => !before.includes(d.id));
          if (added) { clearInterval(pairTimer); status.textContent = 'Paired: ' + added.name; status.className = 'okText'; toast('Paired ' + added.name); }
        } catch (e) { /* keep polling */ }
      };
      tick(); pairTimer = setInterval(tick, 1500);
    } catch (e) { toast(e.message); }
  } });
  root.replaceChildren(el('div', { class: 'card' },
    el('h2', { text: 'Pair a phone' }),
    el('div', { class: 'field' }, el('label', { text: 'Phone name' }), name),
    el('div', { class: 'field' }, el('label', { text: 'What may this phone do?' }), presetRow(permsWrap), permsWrap,
      el('div', { class: 'hint', text: 'You can change this later under Devices. Terminal and screen need a fingerprint on every use.' })),
    go), result);
}

// ---------- File sharing ----------
async function download(name) {
  const res = await api('/api/received/' + encodeURIComponent(name), { raw: true });
  const a = el('a', { href: URL.createObjectURL(await res.blob()), download: name });
  document.body.append(a); a.click(); a.remove();
}
async function sendFiles(files, note) {
  for (const f of files) {
    note.textContent = 'Sending ' + f.name + '...';
    try { await api('/api/send/file?name=' + encodeURIComponent(f.name), { method: 'PUT', body: f, headers: { 'Content-Type': 'application/octet-stream' } }); toast('Queued for the phone: ' + f.name); }
    catch (e) { toast(f.name + ': ' + e.message); }
  }
  note.textContent = 'The phone picks queued items up when it is connected.';
}
async function renderShare() {
  const root = $('#share');
  const note = el('div', { class: 'muted small', text: 'The phone picks queued items up when it is connected.' });
  const picker = el('input', { type: 'file', multiple: true, hidden: true, onchange: () => sendFiles([...picker.files], note) });
  const drop = el('div', { class: 'drop', tabindex: '0', role: 'button', 'aria-label': 'Choose files to send to the phone', onclick: () => picker.click(),
    onkeydown: e => { if (e.key === 'Enter' || e.key === ' ') picker.click(); },
    ondragover: e => { e.preventDefault(); drop.classList.add('over'); }, ondragleave: () => drop.classList.remove('over'),
    ondrop: e => { e.preventDefault(); drop.classList.remove('over'); sendFiles([...e.dataTransfer.files], note); } },
    'Drop files here, or click to choose', picker);
  const link = el('input', { type: 'text', placeholder: 'https://...', 'aria-label': 'Link to send' });
  const sendBox = el('div', { class: 'card' }, el('h2', { text: 'Send to phone' }), drop,
    el('div', { class: 'row mt' }, link, el('button', { class: 'btn', text: 'Send link', onclick: async () => {
      try { await api('/api/send/link', { method: 'POST', json: { url: link.value.trim() } }); toast('Link queued'); link.value = ''; } catch (e) { toast(e.message); }
    } })), note);

  const recvBox = el('div', { class: 'card' });
  async function loadRecv() {
    let r; try { r = await api('/api/received'); } catch (e) { recvBox.replaceChildren(el('p', { class: 'muted', text: e.message })); return; }
    const rows = r.files.map(f => el('tr', {}, el('td', { text: f.name }), el('td', { class: 'muted', text: fmtSize(f.size) }), el('td', { class: 'muted', text: ago(f.time) }),
      el('td', { class: 'actions' },
        el('button', { class: 'btn secondary', text: 'Download', onclick: () => download(f.name).catch(e => toast(e.message)) }), ' ',
        el('button', { class: 'btn danger', text: 'Delete', onclick: async () => { if (!confirm('Delete ' + f.name + ' from the laptop?')) return; try { await api('/api/received/' + encodeURIComponent(f.name), { method: 'DELETE' }); loadRecv(); } catch (e) { toast(e.message); } } }))));
    const links = r.links.map(l => el('li', {}, el('a', { href: l.url, target: '_blank', rel: 'noopener noreferrer', text: l.url }), ' ', el('span', { class: 'muted small', text: l.time.replace('T', ' ').slice(0, 16) })));
    recvBox.replaceChildren(el('div', { class: 'row between' }, el('h2', { text: 'Received from phone' }), el('button', { class: 'btn secondary', text: 'Refresh', onclick: loadRecv })),
      el('div', { class: 'muted small', text: 'Folder: ' + r.dir }),
      rows.length ? el('table', {}, el('tbody', {}, rows)) : el('p', { class: 'muted', text: 'Nothing received yet. On the phone, use Share > Send to laptop.' }),
      links.length ? el('div', {}, el('h3', { class: 'mt', text: 'Links' }), el('ul', {}, links)) : null);
  }
  root.replaceChildren(sendBox, recvBox); loadRecv();
}

// ---------- Settings ----------
async function renderSettings() {
  const root = $('#settings');
  let s; try { s = await api('/api/settings'); } catch (e) { root.replaceChildren(el('p', { class: 'muted', text: e.message })); return; }
  const lines = a => (a || []).join('\n');
  const f = {
    allow: el('textarea', {}, lines(s.files_allow)), sens: el('textarea', {}, lines(s.files_sensitive)), deny: el('textarea', {}, lines(s.files_deny)),
    approval: el('select', {}, ['locked', 'always', 'never'].map(v => el('option', { value: v, selected: s.files_approval === v, text: { locked: 'Only while the laptop is locked', always: 'Every time', never: 'Never' }[v] }))),
    mins: el('input', { type: 'number', min: '0', max: '1440', value: String(s.files_approval_minutes) }),
    ro: el('input', { type: 'checkbox', checked: s.files_read_only }), maxmb: el('input', { type: 'number', min: '1', value: String(s.files_max_mb) }),
    inbox: el('input', { type: 'text', value: s.inbox_dir }), open: el('input', { type: 'checkbox', checked: s.inbox_open_links }),
    inapp: el('input', { type: 'checkbox', checked: s.inbox_require_approval }), vnc: el('input', { type: 'checkbox', checked: s.manage_vnc }),
    unlock: el('input', { type: 'checkbox', checked: s.unlock_enabled }), ut: el('input', { type: 'number', min: '1', max: '30', value: String(s.unlock_timeout_seconds) }),
  };
  const defaults = el('div', {}, permBoxes(s.default_permissions, INFO.known_permissions));
  const field = (label, ctl, hint) => el('div', { class: 'field' }, el('label', { text: label }), ctl, hint ? el('div', { class: 'hint', text: hint }) : null);
  const collect = () => ({
    files_allow: f.allow.value.split('\n'), files_sensitive: f.sens.value.split('\n'), files_deny: f.deny.value.split('\n'),
    files_read_only: f.ro.checked, files_max_mb: parseInt(f.maxmb.value, 10) || 1, files_approval: f.approval.value, files_approval_minutes: parseInt(f.mins.value, 10) || 0,
    inbox_dir: f.inbox.value, inbox_open_links: f.open.checked, inbox_require_approval: f.inapp.checked, manage_vnc: f.vnc.checked,
    unlock_enabled: f.unlock.checked, unlock_timeout_seconds: parseInt(f.ut.value, 10) || 10, default_permissions: checked(defaults),
  });
  const save = async restart => {
    try { await api('/api/settings', { method: 'PUT', json: collect() }); toast(restart ? 'Saved, restarting the agent...' : 'Saved. Restart the agent to apply.');
      if (restart) { await api('/api/restart', { method: 'POST' }); setTimeout(() => location.reload(), 4000); } } catch (e) { toast(e.message); }
  };
  root.replaceChildren(
    el('div', { class: 'card' }, el('h2', { text: 'Files' }),
      field('Folders the phone may browse', f.allow, 'One per line. ~ means your home folder.'),
      field('Folders that always need a fingerprint', f.sens), field('Folders that are never shared', f.deny, 'Always wins over the lists above.'),
      field('When is a fingerprint needed for the folders above?', f.approval),
      field('After a fingerprint, do not ask again for (minutes)', f.mins, '0 = ask every time. Folders in the fingerprint list always ask.'),
      field('Largest file (MB)', f.maxmb), el('label', { class: 'check' }, f.ro, el('span', { text: 'Phone cannot upload into the folders above (read-only)' }))),
    el('div', { class: 'card' }, el('h2', { text: 'Sharing from the phone' }),
      field('Received files are saved in', f.inbox), el('label', { class: 'check' }, f.open, el('span', { text: 'Open links sent from the phone in my browser' })),
      el('label', { class: 'check' }, f.inapp, el('span', { text: 'Ask for a fingerprint for every file sent from the phone' }))),
    el('div', { class: 'card' }, el('h2', { text: 'Unlock and remote screen' }),
      el('label', { class: 'check' }, f.unlock, el('span', { text: 'Allow phone unlock of the lock screen' })), field('Wait for the phone at most (seconds)', f.ut),
      el('label', { class: 'check' }, f.vnc, el('span', { text: 'Switch the VNC server on only while the phone shows the screen (recommended)' }))),
    el('div', { class: 'card' }, el('h2', { text: 'Access for newly paired phones' }), presetRow(defaults), defaults),
    el('div', { class: 'row' }, el('button', { class: 'btn', text: 'Save and restart agent', onclick: () => save(true) }), el('button', { class: 'btn secondary', text: 'Save only', onclick: () => save(false) }),
      el('span', { class: 'muted small', text: 'Config file: ' + (INFO.config_file || '') + ' (the old one is kept as .bak)' })));
}

// ---------- Activity ----------
async function renderActivity() {
  const root = $('#activity');
  const pre = el('pre', { text: 'Loading...' });
  root.replaceChildren(el('div', { class: 'row between' }, el('h2', { text: 'Recent agent activity' }), el('button', { class: 'btn secondary', text: 'Refresh', onclick: renderActivity })), pre);
  try { pre.textContent = await (await api('/api/logs', { raw: true })).text(); pre.scrollTop = pre.scrollHeight; } catch (e) { pre.textContent = e.message; }
}

// ---------- tabs ----------
const RENDER = { devices: renderDevices, pair: renderPair, share: renderShare, settings: renderSettings, activity: renderActivity };
function show(tab) {
  document.querySelectorAll('#tabs button').forEach(b => { b.classList.toggle('active', b.dataset.tab === tab); b.setAttribute('aria-selected', b.dataset.tab === tab); });
  document.querySelectorAll('.panel').forEach(p => p.classList.toggle('active', p.id === tab));
  clearInterval(pairTimer); RENDER[tab]();
}
document.querySelectorAll('#tabs button').forEach(b => b.addEventListener('click', () => show(b.dataset.tab)));
(async function init() {
  if (!TOKEN) { showNoToken(); return; }
  try { INFO = await api('/api/info'); } catch (e) { return; }
  show(WANT_TAB && RENDER[WANT_TAB] ? WANT_TAB : 'devices');
  setInterval(() => { if ($('#devices').classList.contains('active') && !document.hidden && !document.activeElement.closest('#devices input')) renderDevices(); }, 8000);
})();
