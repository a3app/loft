// From the repository root, with puppeteer-core available and
// PUPPETEER_EXECUTABLE_PATH pointing to Chromium:
//   make panel-ui && node --test lab/devstand/panel.e2e.cjs
// Each run builds and starts its own disposable stand. No external URL.
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync, spawn } = require('node:child_process');
const { mkdirSync, mkdtempSync, rmSync, writeFileSync } = require('node:fs');
const { tmpdir } = require('node:os');
const { join } = require('node:path');
const puppeteer = require('puppeteer-core');

const click = (p, selector) => p.$eval(selector, el => el.click());
const value = (p, selector) => p.$eval(selector, el => el.value);
const fill = (p, selector, text, event = 'input') => p.$eval(selector, (el, v, ev) => {
  el.value = v;
  el.dispatchEvent(new Event(ev, { bubbles: true }));
}, text, event);
const get = (p, path) => p.evaluate(async path => {
  const r = await fetch('/api/' + path);
  if (!r.ok) throw Error(path + ' ' + r.status);
  return r.json();
}, path);
async function route(p, name, selector) {
  await p.evaluate(name => { location.hash = name; }, name);
  await p.waitForSelector(selector, { visible: true });
}

async function start(t, saveNode) {
  const tmp = mkdtempSync(join(tmpdir(), 'lp-'));
  const bin = join(tmp, 'devstand');
  t.after(() => rmSync(tmp, { recursive: true, force: true }));
  execFileSync('go', ['build', '-ldflags', '-X github.com/a3app/loft/internal/version.Version=1.0.52-test', '-o', bin, './lab/devstand']);
  const child = spawn(bin, ['-listen', '127.0.0.1:0'], { env: { ...process.env, TMPDIR: tmp } });
  t.after(() => child.kill());
  return new Promise((resolve, reject) => {
    let output = '';
    child.on('error', reject);
    child.on('exit', () => reject(Error(output)));
    child.stderr.on('data', chunk => {
      output += chunk;
      const match = output.match(/http:\/\/127\.0\.0\.1:\d+\//);
      if (match) {
        if (saveNode) saveNode(output.match(/node files in (.+?); setup code/)[1]);
        resolve(match[0]);
      }
    });
  });
}

async function checkSidebar(p) {
  const resize = async (width, side) => {
    await p.setViewport({ width, height: 900 });
    await p.waitForFunction(w => document.querySelector('#side').offsetWidth === w, {}, side);
  };
  const group = '[aria-controls="rail-loft"]';
  const menu = '#rail-loft';
  await resize(960, 264);
  const destinations = () => p.$$eval('#menu a', links => links.map(a => a.hash));
  const allowed = await destinations();
  await resize(959, 72);
  assert.deepEqual(await destinations(), allowed);
  const switchWidth = () => p.$eval('.face', el => el.offsetWidth);
  const before = await switchWidth();
  await p.hover(group);
  await p.waitForSelector(menu, { visible: true });
  assert.equal(await switchWidth(), before);
  await p.hover(menu + ' a');
  await p.hover('.face');
  await p.waitForSelector(menu, { hidden: true });
  await p.click(group);
  await p.hover('.face');
  await p.waitForSelector(menu, { visible: true });
  await p.keyboard.press('Escape');
  await p.waitForSelector(menu, { hidden: true });
  await p.keyboard.press('ArrowDown');
  await p.waitForSelector(menu + ' a:focus');
  await p.keyboard.press('Escape');
  await resize(600, 72);
  await p.click(group);
  await p.click(menu + ' a[href="#members"]');
  await p.waitForFunction(() => location.hash === '#members');
  await route(p, 'segments/10', '#sgName');
  await resize(599, 0);
  await p.click('#menuBtn');
  await p.waitForSelector('#menu a[href="#segments"]', { visible: true });
  await resize(960, 264);
  // CSS can switch widths one animation frame before the resize event.
  await p.waitForSelector('#menuBtn[aria-expanded="false"]');
  await p.click('#foldBtn');
  await resize(768, 72);
  await resize(1200, 72);
  await p.click('#foldBtn');
  await resize(1200, 264);
}

async function checkVLANs(p) {
  const checkTag = async selector => {
    const style = await p.$eval(selector, el => {
      const { fontWeight, color } = getComputedStyle(el);
      return [el.textContent.trim(), fontWeight, color];
    });
    assert.deepEqual(style, ['T', '400', 'rgb(255, 218, 121)'], selector);
  };
  const settled = () => p.waitForFunction(() => !LIVE.saving);
  const choose = async (id, mode) => {
    await click(p, '#sg-cell-' + id + '-0');
    await click(p, '.pj-menu [data-mode=' + mode + ']');
    await settled();
    await p.waitForSelector('#sg-cell-' + id + '-0.' + mode);
  };
  const reload = async () => {
    await p.reload();
    await p.waitForSelector('#sgVid', { visible: true });
    await click(p, '.sg-more button');
  };
  assert.equal(await p.$eval('#sg-port-0', el => el.dataset.mid), 'alice-phone');
  await click(p, '.sg-more button');
  await click(p, '#sg-cell-0-0');
  assert(await p.$('.pj-menu [data-mode=tag]:disabled'));
  await p.keyboard.press('Escape');
  await checkTag('.face .legend .tag');
  await choose(20, 'tag');
  await checkTag('#sg-cell-20-0 .pj-ico');
  await click(p, '#sg-cell-20-0');
  await checkTag('.pj-menu [data-mode=tag] .pj-ico');
  await p.keyboard.press('Escape');
  await choose(30, 'tag');
  const config = (await get(p, 'network')).text;
  assert(config.includes('config member alice-phone tagged 20 30'));
  assert(config.includes('config member alice-phone vlan 10'));
  // Feed the exact file returned by the live helper to the isolated switch.
  const tmp = mkdtempSync(join(tmpdir(), 'lp-vlan-'));
  try {
    const path = join(tmp, 'network.conf');
    writeFileSync(path, config, { mode: 0o600 });
    execFileSync('go', ['test', '-count=1', '-run', '^TestSwitchVLANs$', './lab/devstand'],
      { env: { ...process.env, LOFT_DEVSTAND_VLAN_CONFIG: path }, stdio: 'inherit' });
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
  await reload();
  await click(p, '#sg-port-0');
  const option = (id, mode) => '.chooser [data-netid="' + id + '"][data-mode=' + mode + ']';
  for (const id of [20, 30]) assert(await p.$(option(id, 'tag') + '[aria-pressed=true]'));
  await checkTag(option(20, 'tag'));
  await click(p, option(10, 'tag'));
  await click(p, '#dlgRoot button[onclick*=saveMember]');
  await settled();
  const tagged = (await get(p, 'network')).text;
  assert(tagged.includes('config member alice-phone native none'));
  assert(tagged.includes('config member alice-phone tagged 10 20 30'));
  await reload();
  await choose(10, 'in');
  await choose(20, 'out');
  await choose(30, 'out');
  const single = (await get(p, 'network')).text;
  assert(single.includes('config member alice-phone vlan 10'));
  assert(!single.includes('config member alice-phone tagged'));
  assert(!single.includes('config member alice-phone native none'));
  await click(p, '.sg-more button');
}

test('live panel against the real helper with simulated services', { timeout: 120000 }, async t => {
  let nodeDir;
  const url = await start(t, dir => { nodeDir = dir; });
  const browser = await puppeteer.launch({ executablePath: process.env.PUPPETEER_EXECUTABLE_PATH, headless: true });
  t.after(() => browser.close());
  const errors = [];
  async function tab(hash) {
    const page = await browser.newPage();
    page.on('pageerror', e => errors.push(e.message));
    page.setDefaultTimeout(10000);
    // Exercise two real polling callbacks without waiting a minute.
    await page.evaluateOnNewDocument(() => {
      const interval = window.setInterval;
      window.setInterval = (fn, delay, ...args) => {
        if (delay === 30000) { window.pollPanel = fn; return 0; }
        return interval(fn, delay, ...args);
      };
    });
    await page.goto(url + hash);
    return page;
  }
  // Package presence is simulated in this stand's private filesystem. The
  // real helper generates the configs, profile links and QR codes.
  const fixture = join(nodeDir, '..', 'fs');
  const bin = join(fixture, 'usr/local/lib/loft-panel/xray');
  const units = join(fixture, 'etc/systemd/system');
  const tls = join(nodeDir, '..', 'etc/tls');
  mkdirSync(bin, {recursive:true});
  mkdirSync(units, {recursive:true});
  writeFileSync(join(bin, 'xray'), '');
  mkdirSync(join(fixture, 'opt/loft-accel/sbin'), {recursive:true});
  writeFileSync(join(fixture, 'opt/loft-accel/sbin/accel-pppd'), '');
  for (const proto of ['vless','trojan','ss','sstp']) writeFileSync(join(units, 'loft-' + proto + '.service'), '');
  execFileSync('openssl', ['req','-x509','-newkey','rsa:2048','-nodes','-days','1','-subj','/CN=vpn.example.net',
    '-keyout',join(tls,'privkey.pem'),'-out',join(tls,'fullchain.pem')], {stdio:'ignore'});
  const p = await tab('');
  await p.waitForSelector('#w1a', { visible: true });
  const fields = { '#w1code': '000000-000000', '#w1b': 'Temp-loft.12-local', '#w1c': 'Temp-loft.12-local' };
  for (const [s, v] of Object.entries(fields)) await fill(p, s, v);
  for (const lang of ['en', 'ru']) {
    await p.select('#w1d', lang);
    for (const [s, v] of Object.entries(fields)) assert.equal(await value(p, s), v);
  }
  await click(p, '.wz-foot .pri');
  for (let i = 0; i < 3; i++) {
    await p.waitForSelector('.wz-foot .ghost:not([disabled])', { visible: true });
    const button = await p.$('.wz-foot .ghost');
    await button.click();
    await p.waitForFunction(el => !el.isConnected, {}, button);
  }
  await p.waitForSelector('.wz-body .pk-g');
  await click(p, '.wz-foot .pri');
  await p.waitForSelector('#page .cards', { visible: true });
  assert.match(await p.$eval('#foot .foot-about', el => el.textContent), /1\.0\.52-test/);

  await route(p, 'members', 'tr[onclick*=bob]');
  await p.waitForFunction(() => pkgOn('Сервер VLESS') && pkgOn('Сервер Trojan') && pkgOn('Сервер Shadowsocks') && pkgOn('Сервер SSTP'));
  await click(p, 'tr[onclick*=bob]');
  for (const proto of ['vless','trojan','ss','sstp']) await click(p, '[data-mp='+proto+']');
  await click(p, '#dlgRoot button[onclick*=saveMember]');
  await p.waitForSelector('#dlgRoot [data-kind=ss]', { visible: true });
  const links = await get(p, 'members/key?id=bob');
  for (const proto of ['loft','vless','trojan','ss']) {
    await click(p, '#dlgRoot [data-kind=' + proto + ']');
    const k = proto === 'loft' ? links : links.member_profiles[proto];
    assert(k.link.startsWith('loft://'));
    assert(k.qr.includes('<svg'));
    assert(k.file.includes('type: ' + (proto === 'loft' ? 'get' : 'loft-' + proto)));
    assert(await p.$eval('#klink', (el, link) => el.textContent.includes(link), k.link));
    assert(await p.$eval('#memberProfile .qr svg', el => !!el.viewBox.baseVal.width));
    assert(await p.evaluate(({file,proto}) => {
      const download = LIVE.download;
      try {
        let called = false;
        LIVE.download = (name, data) => { called = name === (proto === 'loft' ? 'bob' : 'bob-' + proto) + '.loft' && file === data; };
        document.querySelector('#memberProfile [data-profile-download]').click();
        return called;
      } finally { LIVE.download = download; }
    }, { file: k.file, proto }));
    if (proto === 'loft') continue;
    assert(links[proto].startsWith(proto + '://'));
    assert(links[proto + '_qr'].includes('<svg'));
    await click(p, '#memberModes [data-mode=proxy]');
    assert(await p.$eval('#klink', (el, link) => el.textContent.includes(link), links[proto]));
    assert.equal(await p.$('#memberProfile [data-profile-download]'), null);
    assert(await p.$eval('#memberProfile', (el, key) => !el.textContent.includes(key), links.key));
    await click(p, '#memberModes [data-mode=member]');
    assert(await p.$eval('#klink', (el, link) => el.textContent.includes(link), k.link));
  }
  await click(p, '#dlgRoot [data-kind=sstp]');
  const vpn = new URL(links.sstp);
  assert(await p.evaluate(file => {
    const download = LIVE.download;
    try {
      let valid = false;
      LIVE.download = (name, data) => { valid = name === 'bob-sstp.loft' && file === data && data.includes('kind: sstp'); };
      document.querySelector('#memberProfile [data-profile-download]').click();
      return valid;
    } finally { LIVE.download = download; }
  }, links.sstp_file));
  assert.equal(vpn.protocol, 'sstp:');
  assert.equal(vpn.port, '4435');
  assert(await p.$eval('#memberModes', el => el.hidden));
  assert(await p.$eval('#memberProfile .qr svg', el => !!el.viewBox.baseVal.width));
  assert(await p.$eval('#memberProfile', (el, key) => !el.textContent.includes(key), links.key));
  for (const [i, v] of [vpn.host, vpn.username, vpn.password].entries()) {
    assert(await p.$eval('#sstp-' + i, (el, value) => !!value && el.textContent === value, v));
  }
  await click(p, '.dlg-top button');
  await click(p, 'tr[onclick*=bob]');
  for (const proto of ['vless','trojan','ss','sstp']) await click(p, '[data-mp='+proto+']');
  await click(p, '#dlgRoot button[onclick*=saveMember]');
  await p.waitForFunction(() => LIVE.mp?.bob?.join() === 'loft');
  const revoked = await get(p, 'members/key?id=bob');
  assert(!revoked.vless && !revoked.trojan && !revoked.ss && !revoked.sstp && !revoked.member_profiles);

  // Test on the disposable helper. The stand has no live node and never opens WAN ports.
  await route(p, 'forward', 'button[onclick*="forwardEdit(-1)"]');
  await click(p, 'button[onclick*="forwardEdit(-1)"]');
  assert.equal(await value(p, '#fwKind'), 'https');
  assert.equal(await value(p, '#fwAccess'), 'login');
  await fill(p, '#fwDomain', 'site.example.net');
  await p.select('#fwAccess', 'selected');
  assert(await p.$eval('#fwACLBox', el => !el.hidden));
  await click(p, '#fwSave');
  assert(await p.$eval('#fwErr', el => !el.hidden && !!el.textContent));
  await click(p, '#fwACLBox .fwUser');
  await click(p, '#fwOn');
  await click(p, '#fwSave');
  await p.waitForFunction(() => !LIVE.fwSaving);
  const fwDraft = (await get(p, 'forward')).table.rules[0];
  assert.equal(fwDraft.on, false);
  assert.equal(fwDraft.domain, 'site.example.net');
  assert.equal(fwDraft.users.length, 1);
  await click(p, '#page tr[onclick*="forwardEdit(0)"]');
  assert.equal(await value(p, '#fwAccess'), 'selected');
  assert(await p.$eval('#fwACLBox .fwUser', el => el.checked));
  await click(p, '#fwOn');
  await p.select('#fwKind', 'rdp');
  assert.equal(await value(p,'#fwTo'), '3389');
  assert.equal(await value(p,'#fwAccess'), 'ip');
  assert(await p.$eval('#fwDomainBox', el => el.hidden));
  await p.select('#fwTarget', '');
  await fill(p, '#fwIP', '10.77.20.21');
  await fill(p, '#fwSources', '192.0.2.0/24');
  await click(p, '#fwSave');
  await p.waitForFunction(() => !LIVE.fwSaving);
  assert.equal(await p.$eval('#dlgRoot', e => e.querySelector('#fwErr')?.textContent || ''), '');
  const fw = await get(p,'forward');
  assert.equal(fw.table.rules[0].to, 3389);
  assert.equal(fw.table.rules[0].ip, '10.77.20.21');
  assert.equal(fw.table.rules[0].kind, 'both');
  await click(p, '#page tr[onclick*="forwardEdit(0)"]');
  await click(p, '#fwRemove');
  await click(p, '#fwDelete');
  await p.waitForFunction(() => !LIVE.fwSaving);
  assert.equal((await get(p,'forward')).table.rules.length, 0);

  await checkDeviceTarget(p, nodeDir);

  // A slow overview must not keep an authenticated switch hidden.
  const slow = await browser.newPage();
  let held;
  await slow.setRequestInterception(true);
  slow.on('request', r => {
    if (new URL(r.url()).pathname === '/api/overview') { held = r; return; }
    return r.continue();
  });
  await slow.goto(url + '#segments/10');
  await slow.waitForSelector('#sg-port-0', { visible: true, timeout: 8000 });
  assert(held && !held.isInterceptResolutionHandled());
  await held.continue();
  await slow.close();
  await p.bringToFront();
  await route(p, 'segments/10', '#sgName');
  await checkSidebar(p);
  await checkVLANs(p);
  const conf = 'button.tab[onclick*="conf"]';
  await p.setViewport({ width: 375, height: 812 });
  assert(await p.$eval(conf, el => el.getBoundingClientRect().right <= innerWidth));
  // With one row, all four ports fit in the space freed by the gateway and labels.
  const compact = () => p.waitForFunction(() => {
    const grid = document.querySelector('.sg'), wrap = grid.querySelector('.sg-wrap');
    return !grid.querySelector('.sg-side').offsetWidth &&
      wrap.getBoundingClientRect().left === grid.getBoundingClientRect().left &&
      wrap.querySelectorAll('.port').length === 4 && wrap.scrollWidth === wrap.clientWidth &&
      document.querySelector('.sg-nav').hidden;
  });
  await compact();
  assert(await p.$eval('.face', face => {
    const add = face.querySelector('.sg-add').getBoundingClientRect();
    const icon = face.querySelector('.sg-add .jack').getBoundingClientRect();
    return Math.abs((icon.left - add.left) - (face.getBoundingClientRect().right - icon.right)) <= 1;
  }));
  const addLeft = await p.$eval('.sg-add button', el => el.getBoundingClientRect().left);
  await click(p, '.sg-more button');
  await p.waitForSelector('.sg-nav input', { visible: true });
  assert(await p.$eval('.face', face => {
    const left = face.getBoundingClientRect().left;
    const right = face.querySelector('.sg-wrap').getBoundingClientRect().left;
    return [...face.querySelectorAll('.sg-wan .jack,.sg-lab b,.sg-lab .sub')].every(el => {
      const box = el.getBoundingClientRect();
      return Math.abs((box.left - left) - (right - box.right)) <= 1;
    });
  }));
  const fixedPorts = () => p.$$eval('.sg-wan,.sg-wan + .sg-lab,.sg-add button', els =>
    els.map(el => el.getBoundingClientRect().x));
  const fixed = await fixedPorts();
  assert.equal(fixed.length, 3);
  assert.equal(fixed[0], fixed[1]);
  assert.equal(fixed[2], addLeft);
  assert(fixed[2] > fixed[0] && fixed[2] < 375);
  // Only member ports scroll. Keep the same first port when both views overflow.
  await p.setViewport({ width: 320, height: 812 });
  await click(p, '.sg-more button');
  await p.waitForSelector('.sg-nav input', { visible: true });
  await p.click('.sg-nav button:last-child');
  await p.waitForFunction(() => {
    const wrap = document.querySelector('.sg-wrap');
    return Math.abs(wrap.scrollLeft - wrap.querySelector('.port').getBoundingClientRect().width) <= 1 &&
      document.querySelector('.sg-nav input').value === '1';
  });
  await click(p, '.sg-more button');
  await p.waitForFunction(() => document.querySelector('.sg-wrap').scrollLeft > 0);
  await p.setViewport({ width: 375, height: 812 });
  await p.waitForFunction(() => document.querySelector('.sg-nav input').max === '1');
  assert.deepEqual(await fixedPorts(), fixed);
  await p.focus('.sg-nav input');
  await p.keyboard.press('End');
  assert(await p.$eval('.sg-wrap', el =>
    Math.abs(el.scrollLeft + el.clientWidth - el.scrollWidth) <= 1));
  await p.click('.sg-add button');
  await p.waitForSelector('#dlgRoot .dlg', { visible: true });
  await click(p, '.dlg-top button');
  await click(p, '.sg-more button');
  await compact();
  await fill(p, '#sgName', 'family-new');
  await p.$eval('#sgName', el => { el.focus(); el.setSelectionRange(1, 4); });
  await p.evaluate(async () => { await pollPanel(); await pollPanel(); });
  assert.deepEqual(await p.$eval('#sgName', el =>
    [el.value, el.selectionStart, el.selectionEnd, el === document.activeElement]), ['family-new', 1, 4, true]);
  await p.setViewport({ width: 1200, height: 840 });
  await p.waitForSelector('.sg-nav', { hidden: true });

  await click(p, conf);
  const original = await value(p, '#cfgTx');
  const draft = original.replace('mtu 1280', 'mtu 1340');
  const apply = 'button[onclick="applyAll()"]';
  await fill(p, '#cfgTx', draft);
  assert(await p.$eval(apply, el => el.disabled));
  await p.waitForSelector(apply + ':enabled');
  const toggle = 'input[onchange*="bob"]';
  await route(p, 'members', toggle);
  await click(p, toggle);
  assert.equal((await get(p, 'network')).text, original);
  await route(p, 'segments/10', conf);
  await click(p, conf);
  assert.equal(await value(p, '#cfgTx'), draft);
  await fill(p, '#cfgTx', draft + 'badcommand\n');
  await p.waitForSelector('.cfg.bad');
  assert(await p.$eval(apply, el => el.disabled));
  await click(p, 'button[onclick="showDiff()"]');
  assert(await p.$eval('#dlgRoot ' + apply, el => el.disabled));
  await click(p, '.dlg-top button');
  assert.equal(await value(p, '#cfgTx'), draft + 'badcommand\n');
  const extra = [
    'config member bob tags lab', 'config member bob rate_bps 2000000',
    'session ttl_ms 86400000', 'session rate_bps 20000000',
    'ip route 192.168.10.0/24 member bob description lab lan', 'ip route 10.20.0.0/16 tag lab'
  ];
  const checked = draft + extra.join('\n') + '\n';
  await fill(p, '#cfgTx', checked);
  await p.waitForSelector(apply + ':enabled');
  await click(p, apply);
  await p.waitForSelector('.net-pending', { hidden: true });
  assert.equal((await get(p, 'network')).text, checked);

  await route(p, 'members', toggle);
  await click(p, 'tr[onclick*=bob]');
  await fill(p, '#m3', '10.77.10.107');
  await click(p, '#dlgRoot button[onclick*=saveMember]');
  assert.equal(await value(p, '#m3[aria-invalid=true]'), '10.77.10.107');
  await click(p, '.dlg-top button');
  await click(p, toggle);
  await p.waitForFunction(() => !LIVE.saving);
  const edited = (await get(p, 'network')).text;
  for (const line of [...extra, 'disable member bob']) assert(edited.includes(line), line);

  const chip = 'button.m-chip[data-value=guest-01]';
  await route(p, 'iface-priorities/use', chip);
  await p.focus(chip);
  await p.keyboard.press('Enter');
  await p.select('#policyChoice', 'direct');
  await click(p, '#policySave');
  await p.waitForSelector(chip, { hidden: true });
  await p.focus('.pl-item[onclick*="(\'direct\')"]');
  await p.keyboard.press('Enter');
  assert(await p.$(chip));

  const newRule = 'button[onclick="LIVE.openRule(-1)"]';
  await route(p, 'channels', newRule);
  await click(p, newRule);
  await p.select('#ru1', 'vlan');
  await p.select('#ru2', '10');
  await p.select('#ru3', 'default');
  await click(p, '#dlgRoot button[onclick*=ruleSave]');
  await p.waitForSelector('#ru3', { hidden: true });
  await p.goto(url + '#segments/10');
  await p.reload();
  // During boot the hidden template already has this field, before the live network arrives.
  await p.waitForSelector('#sgVid', { visible: true });
  // Renumbering a segment must update tagged ports as well as native ones.
  await click(p, '.sg-more button');
  const other = await p.$eval('#sg-port-1', el => el.dataset.mid);
  for (const vlan of [10, 30]) {
    await click(p, '#sg-cell-' + vlan + '-1');
    await click(p, '.pj-menu [data-mode=tag]');
    await p.waitForFunction(() => !LIVE.saving);
  }
  await fill(p, '#sgVid', '11');
  await click(p, 'form[onsubmit*=saveSeg] button[type=submit]');
  await p.waitForFunction(() => !LIVE.saving);
  const taggedLine = 'config member ' + other + ' tagged ';
  assert((await get(p, 'network')).text.includes(taggedLine + '11 30'));
  const rules = (await get(p, 'channels')).rules.rules;
  assert.deepEqual(rules.filter(x => x.match === 'vlan').map(x => x.value), ['11']);
  assert(rules.some(x => x.value === 'guest-01' && x.via === 'direct'));
  const del = 'button[onclick*="delVlan(30)"]';
  await route(p, 'segments/30', del);
  await click(p, del);
  await click(p, '.dlg-top button');
  assert((await get(p, 'network')).text.includes('create vlan 30'));
  await click(p, del);
  await click(p, '#dlgRoot button[onclick*="LIVE.deleteSegment"]');
  await p.waitForFunction(() => !LIVE.saving);
  const remaining = (await get(p, 'network')).text;
  assert(!remaining.includes('create vlan 30'));
  assert(remaining.split('\n').includes(taggedLine + '11'));
  assert(remaining.includes('config member ' + other + ' vlan 20'));

  let reads = 0, polls = 0;
  const copies = ['available', 'expired', 'pending'].map(id => ({
    kind: 'backup', id, name: id + '.lpbak', at: new Date(), size: 15, upload: id === 'pending', parts: ['node'], ok: true
  }));
  await p.setRequestInterception(true);
  p.on('request', req => {
    const path = new URL(req.url()).pathname;
    if (path === '/api/system/backup') {
      return req.respond({ status: 200, contentType: 'application/json', body: JSON.stringify({
        runs: copies, local: [copies[0], copies[2]], stores: [], keep: 14, schedule: 'off'
      }) });
    }
    if (path === '/api/system/backup/job') {
      if (++polls === 1) return req.respond({ status: 401 });
      return req.respond({ status: 200, contentType: 'application/json', body: JSON.stringify({
        id: 'restore-test', state: 'error', error: 'files restored, service checks failed (previous copy pre.lpbak): start loft-node: failed'
      }) });
    }
    if (path === '/api/nodecfg' && req.method() === 'GET' && ++reads === 1) {
      return req.respond({ status: 503, contentType: 'application/json', body: '{"error":"service unavailable"}' });
    }
    return req.continue();
  });
  const retry = 'button[onclick*=retryPage]';
  await route(p, 'node', retry);
  await click(p, retry);
  await p.waitForSelector('#nd2');
  assert.equal(reads, 2);
  const second = await tab('#node');
  await second.waitForSelector('#nd5', { visible: true });
  // Visibility checks wait for animation frames in the active tab.
  await p.bringToFront();
  await fill(p, '#nd2', ':9443', 'change');
  await click(p, 'button[onclick*=ndApply]');
  await p.waitForSelector('button[onclick*=ndApply]', { hidden: true });
  assert(await p.$$eval('#page dd', rows => rows.some(row => row.textContent.trim() === ':9443')));
  await second.bringToFront();
  await second.select('#nd5', '4');
  await click(second, 'button[onclick*=ndApply]');
  await second.waitForSelector('button[onclick*=ndMerge]');
  await click(second, 'button[onclick*=ndMerge]');
  assert.equal(await value(second, '#nd2'), ':9443');
  assert.equal(await value(second, '#nd5'), '4');
  await click(second, 'button[onclick*=ndApply]');
  await second.waitForSelector('button[onclick*=ndApply]', { hidden: true });
  const cfg = await get(second, 'nodecfg');
  assert.equal(cfg.listen, ':9443');
  assert.equal(cfg.get_h2, 4);
  await p.bringToFront();
  await route(p, 'system', 'button[onclick*="openRestore"]');
  assert.equal(await p.$$eval('tr button[onclick*="openRestore"]', els => els.length), 1);
  await click(p, 'button[onclick*="openRestore"]');
  assert.deepEqual(await p.$$eval('#rs1 option', els => els.map(el => el.value)), ['run:available', 'file']);
  await click(p, '.dlg-top button');
  // Simulate the connection to the old panel ending, then a new login
  // with the same pending restore. The service error must remain visible.
  await p.evaluate(() => sessionStorage.setItem('restoreJob', 'restore-test'));
  await p.reload();
  await p.waitForSelector('#dlgRoot .dlg-body', { visible: true, timeout: 20000 });
  assert.equal(polls, 2);
  assert.match(await p.$eval('.dlg-body', el => el.innerText), /loft-node/);
  assert.equal(await p.evaluate(() => sessionStorage.getItem('restoreJob')), null);

  // Anonymous state has neither version nor LED mode. A password login
  // must restore both before the very first render of a bookmarked switch.
  await route(p, 'settings', '#stQRLogo');
  await click(p, '#stPortAct');
  await p.waitForFunction(() => LIVE.st.port_activity === true);
  await p.setViewport({ width: 375, height: 825 });
  await click(p, '#qrSample button');
  const checkGrid = () => p.waitForFunction(() => {
    const svg = document.querySelector('.qr-large[open] svg');
    if (!svg) return false;
    const { x, y, width, height } = svg.getBoundingClientRect();
    const px = n => Math.abs(n * devicePixelRatio - Math.round(n * devicePixelRatio)) < 0.05;
    return width === height && px(x) && px(y) && px(width / svg.viewBox.baseVal.width) &&
      Math.abs(x * 2 + width - innerWidth) <= 1 && Math.abs(y * 2 + height - innerHeight) <= 1;
  });
  await checkGrid();
  await p.setViewport({ width: 826, height: 320 });
  await checkGrid();
  await p.keyboard.press('Escape');
  await p.waitForSelector('.qr-large', { hidden: true });
  const profile = await browser.createBrowserContext();
  const fresh = await profile.newPage();
  fresh.on('pageerror', e => errors.push(e.message));
  await fresh.goto(url + '#segments/0');
  await fresh.waitForSelector('#lg2', { visible: true });
  await fill(fresh, '#lg2', fields['#w1b']);
  await click(fresh, 'form[onsubmit*=submitLogin] button[type=submit]');
  await fresh.waitForSelector('#sg-port-0', { visible: true });
  await fresh.hover('#sg-port-0');
  assert.equal(await fresh.$$eval('#sg-port-0 .led', lights => lights.length), 2);
  assert(await fresh.$eval('#sg-port-0 .jack', jack =>
    jack.getBoundingClientRect().top - jack.closest('.sg-wrap').getBoundingClientRect().top >= 1));
  assert.match(await fresh.$eval('#foot .foot-about', el => el.textContent), /1\.0\.52-test/);

  // Use only the disposable stand's key and test files.
  const now = '#page button[onclick="LIVE.backupNow()"]';
  await route(fresh, 'system', now);
  assert(await fresh.$eval(now, el => el.disabled));
  assert.match(await fresh.$eval('#page', el => el.innerText), /Приостановлено до создания фразы/);
  await click(fresh, '#page button[onclick="LIVE.newPhrase()"]');
  await click(fresh, '#dlgRoot button[onclick="LIVE.phraseGo()"]');
  await fresh.waitForSelector('#bkph', { visible: true });
  await click(fresh, '#dlgRoot button[onclick*="LIVE.backupNow"]');
  await fresh.waitForSelector('#page tr button[onclick*="openRestore"]', { visible: true });
  const bk = await get(fresh, 'system/backup');
  assert(bk.key && bk.schedule === 'daily' && bk.runs.length === 1 && bk.runs[0].ok);
  assert(bk.runs[0].size > 0 && bk.local.some(f => f.name === bk.runs[0].name));
  assert.doesNotMatch(await fresh.$eval('#page', el => el.innerText), /Приостановлено до создания фразы/);
  await profile.close();
  assert.deepEqual(errors, []);
});

test('startup retries reads, never exposes demo data, and loads only the selected locale', { timeout: 90000 }, async t => {
  const url = await start(t);
  const browser = await puppeteer.launch({ executablePath: process.env.PUPPETEER_EXECUTABLE_PATH, headless: true });
  t.after(() => browser.close());
  const p = await browser.newPage();
  p.setDefaultTimeout(14000);
  await p.setCacheEnabled(false);
  await p.setRequestInterception(true);
  let live = 0, states = 0, blockScript = true, blockState = false;
  const packs = [], writes = [];
  p.on('request', r => {
    const path = new URL(r.url()).pathname;
    if (r.method() !== 'GET') writes.push(path);
    if (path === '/en.js' || path === '/zh.js') packs.push(path);
    if (path === '/live.js' && (++live === 1 || blockScript)) return r.abort();
    if (path === '/api/state' && ++states === 5) return;
    if (path === '/api/state' && (states === 1 || blockState)) {
      return r.respond({ status: 200, contentType: 'application/json', body: '{"setup":' });
    }
    return r.continue();
  });
  const fallback = async () => {
    await p.waitForSelector('#lp-retry:not([hidden])', { visible: true });
    assert.equal(await p.$eval('#app', el => getComputedStyle(el).visibility), 'hidden');
    assert.equal(await p.$eval('#full', el => getComputedStyle(el).visibility), 'hidden');
  };
  await p.goto(url);
  await fallback();
  assert.equal(live, 2);
  assert.equal(states, 0);
  blockScript = false;
  live = 0;
  await click(p, '#lp-retry');
  await p.waitForSelector('#w1a', { visible: true });
  assert.equal(live, 2);
  assert.equal(states, 2);
  assert.deepEqual(packs, []);
  for (const lang of ['en', 'zh', 'ru']) {
    await p.select('#w1d', lang);
    await p.waitForFunction(l => document.documentElement.lang === l, {}, lang === 'zh' ? 'zh-CN' : lang);
  }
  assert.deepEqual(packs, ['/en.js', '/zh.js']);
  blockState = true;
  await p.reload();
  await fallback();
  assert.equal(states, 4);
  // Drop a state request without returning any headers. The timeout must
  // abort it, and the next read must recover without a navigation loop.
  blockState = false;
  await p.evaluateOnNewDocument(() => {
    const schedule = window.setTimeout;
    window.setTimeout = (fn, ms, ...args) => schedule(fn, ms === 12000 ? 700 : ms, ...args);
  });
  await click(p, '#lp-retry');
  await p.waitForSelector('#w1a', { visible: true });
  assert.equal(states, 6);
  assert.deepEqual(writes, []);
});

// The disposable helper reads the same live and retained records as on a node.
// Two real GET clients and address reuse are exercised in server/ingress.
async function checkDeviceTarget(p, nodeDir) {
  const devices = ['Windows','Android'].map((platform,i) => ({
    member:'guest-01', front:i?'loft-trojan':'loft-vless', device:'dv1-' + String(i+1).repeat(40),
    inst:'test-' + i, platform, ip:'10.77.30.' + (40+i)
  }));
  function report(n) {
    writeFileSync(join(nodeDir,'node-status.json'),JSON.stringify({
      at:new Date(), members:devices.slice(0,n), devices
    }));
  }
  const proxy = {member:'guest-01',inst:'proxy:ss',ip:'10.77.30.42',front:'ss',rx:1200,tx:1100};
  writeFileSync(join(nodeDir,'node-status.json'), JSON.stringify({at:new Date(), members:[...devices, proxy], devices}));
  await route(p,'segments/30','#sgName');
  const port = '.port[data-mid="guest-01"]';
  const count = port+' .port-count';
  await p.evaluate(()=>LIVE.loadPresence(true));
  assert.equal(await p.$eval(count,el=>el.innerText),'3');
  await click(p,port);
  assert(await p.$$eval('.conn-h',cards=>cards.some(el=>el.textContent.includes('Shadowsocks') && el.textContent.includes('10.77.30.42'))));
  assert(await p.$$eval('.conn .meta', rows => rows.some(r => r.textContent.includes('Loft · Trojan')) && rows.some(r => r.textContent.includes('Loft · VLESS'))));
  // The proxy has a switch session but cannot receive a port forward.
  report(2);
  assert.equal(await p.$$eval('.conn-foot [data-device]',els=>els.length),2);
  await click(p,'.conn-foot [data-device="'+devices[1].device+'"]');
  await p.waitForSelector('#fwDevices input:checked');
  assert.equal(await value(p,'#fwDevices input:checked'),devices[1].device);
  await p.evaluate(()=>closeDlg());
  report(1);
  await p.evaluate(()=>LIVE.loadPresence(true));
  assert.equal(await p.$eval(count,el=>el.hidden),true);
  await route(p,'forward','button[onclick*="forwardEdit(-1)"]');
  await p.evaluate(()=>LIVE.forwardRefresh());
  await click(p,'button[onclick*="forwardEdit(-1)"]');
  await p.select('#fwKind','rdp');
  await fill(p,'#fwSources','192.0.2.0/24');
  await p.select('#fwTarget','guest-01');
  assert.equal(await p.$eval('#fwSave',el=>el.disabled),true);
  assert.equal(await p.$$eval('#fwDevices input',els=>els.length),2);
  await click(p,'#fwDevices input[value="'+devices[1].device+'"]');
  assert.match(await p.$eval('#fwPreview',el=>el.innerText),/Android/);
  await p.select('#fwTarget','bob');
  assert.equal(await p.$eval('#fwDevices',el=>el.hidden),true);
  assert.equal(await p.$eval('#fwSave',el=>el.disabled),false);
  await p.select('#fwTarget','guest-01');
  assert.equal(await p.$eval('#fwSave',el=>el.disabled),true);
  await click(p,'#fwDevices input[value="'+devices[1].device+'"]');
  await click(p,'#fwSave');
  await p.waitForFunction(()=>!LIVE.fwSaving);
  const rule = (await get(p,'forward')).table.rules[0];
  assert.equal(rule.device,devices[1].device);
  assert.equal(rule.member,'guest-01');
  assert(!rule.ip);
  writeFileSync(join(nodeDir,'forward-status.json'),JSON.stringify({[rule.id]:{waiting:true,active:0,count:0,bytes:0}}));
  await p.evaluate(()=>LIVE.forwardRefresh());
  assert.match(await p.$eval('#page',el=>el.innerText),/Ожидает устройство/);
  await click(p,'#page tr[onclick*="forwardEdit(0)"]');
  assert.equal(await value(p,'#fwDevices input:checked'),devices[1].device);
  await click(p,'#fwRemove');
  await click(p,'#fwDelete');
  await p.waitForFunction(()=>!LIVE.fwSaving);
  report(0);
}
