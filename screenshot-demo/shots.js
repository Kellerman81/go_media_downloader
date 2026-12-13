// Takes the documentation screenshots from the running demo app.
//
//   cd screenshot-demo
//   podman run --rm --network host -v "$PWD":/out:z ghcr.io/puppeteer/puppeteer \
//     sh -c 'cp /out/shots.js ./s.js && node s.js [name ...]'
//
// Writes shots/<name>.png; with names given, only those. copy_shots.sh
// copies them into docs/screenshots.
const puppeteer = require('puppeteer');
const base = process.env.BASE || 'http://127.0.0.1:9393';
const sleep = ms => new Promise(r => setTimeout(r, ms));

const click = sel => async p => { await p.evaluate(s => { const e = document.querySelector(s); if (e) { e.click(); } }, sel); await sleep(1200); };
const openItem = (type, id) => async p => { await p.evaluate((t, i) => openLibraryItem(t, i), type, id); await sleep(2000); };
const clickText = text => async p => {
  await p.evaluate(t => { const b = [...document.querySelectorAll('button, a')].find(e => e.textContent.trim() === t); if (b) { b.click(); } }, text);
  await sleep(20000);
};
const pick = (sel, value) => async p => {
  await p.evaluate((s, v) => { const e = document.querySelector(s); e.value = v; e.dispatchEvent(new Event('change', { bubbles: true })); }, sel, value);
  await sleep(2500);
};
const scrollTo = sel => async p => { await p.evaluate(s => { const e = document.querySelector(s); if (e) { e.scrollIntoView({ block: 'start' }); window.scrollBy(0, -70); } }, sel); await sleep(600); };

// name, path, extra action, full page
const shots = [
  ['dashboard', '/admin'],
  ['library-movies', '/library?group=movie_Movies'],
  ['library-series', '/library?group=serie_Series'],
  ['library-music', '/library?group=music_Music'],
  ['library-audiobooks', '/library?group=audiobook_Audiobooks'],
  ['library-books', '/library?group=book_Books'],
  ['library-comics', '/library?group=comic_Comics'],
  ['library-movie-detail', '/library?group=movie_Movies', openItem('movie', 2)],
  ['library-series-detail', '/library?group=serie_Series', openItem('series', 1)],
  ['library-music-player', '/library?group=music_Music', async p => { await p.evaluate(() => libPlayAll(false)); await sleep(3500); }],
  ['photos', '/photos'],
  ['photos-map', '/photos', async p => { await p.evaluate(() => phGeoToggle(true)); await sleep(3500); }],
  ['games', '/games'],
  ['calendar', '/calendar'],
  ['wanted', '/admin/wanted'],
  ['metadata-search', '/metadata-search'],
  ['inbox', '/admin/inbox'],
  ['requests', '/admin/inbox#inbox-requests'],
  ['users', '/admin/users'],
  ['account-playback', '/account#acc-playback'],
  ['statistics', '/admin/statistics'],
  ['jobs', '/admin/jobmanagement'],
  ['database-table', '/admin/database/dbmovies'],
  ['setup-wizard', '/admin/wizard'],
  ['config-media', '/admin/config/media'],
  ['config-indexers', '/admin/config/indexers'],
  ['config-downloader', '/admin/config/downloader'],
  ['config-export', '/admin/config/export'],
  ['quality-priorities', '/admin/quality-priorities', pick('#qpProfile', 'HD')],
  ['quality-priorities-music', '/admin/quality-priorities', pick('#qpProfile', 'Music')],
  ['config-check', '/admin/config-check', clickText('Run the check')],
  ['connection-check', '/admin/connection-check', clickText('Check all connections')],
  ['service-health', '/admin/service-health'],
  ['mail-templates', '/admin/mail-templates'],
  ['exports', '/admin/exports'],
  ['help', '/help'],
];

(async () => {
  const only = process.argv.slice(2);
  const browser = await puppeteer.launch({ args: ['--no-sandbox'] });
  const p = await browser.newPage();
  await p.setViewport({ width: 1440, height: 900 });
  await p.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: 'light' }]);
  const errs = [];
  p.on('pageerror', e => errs.push(e.message));
  await p.goto(base + '/login');
  await p.evaluate(async () => { await fetch('/login', { method: 'POST', body: new URLSearchParams({ username: 'admin', password: 'mysecure' }) }); });
  for (const [name, path, action] of shots) {
    if (only.length && !only.includes(name)) { continue; }
    try {
      await p.goto(base + path, { waitUntil: 'networkidle2', timeout: 30000 });
      await sleep(1200);
      if (action) { await action(p); }
      await p.screenshot({ path: '/out/shots/' + name + '.png' });
      console.log('ok', name);
    } catch (e) {
      console.log('FAIL', name, e.message);
    }
  }
  if (errs.length) { console.log('page errors:', [...new Set(errs)].join(' | ')); }
  await browser.close();
})();
