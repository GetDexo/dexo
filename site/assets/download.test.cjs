const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, 'download.js'), 'utf8');

async function render(release, ok = true) {
  const cards = ['darwin', 'linux', 'windows'].map(os => {
    const target = {
      links: [{ href: 'https://github.com/GetDexo/dexo/releases/latest' }],
      replaceChildren(...links) { this.links = links; },
    };
    return {
      os, target,
      getAttribute() { return os; },
      querySelector() { return target; },
    };
  });
  let pending;
  const document = {
    querySelectorAll() { return cards; },
    createElement() { return { setAttribute(name, value) { this[name] = value; } }; },
  };
  vm.runInNewContext(source, {
    document,
    Set,
    fetch() { pending = Promise.resolve({ ok, json: () => release }); return pending; },
  });
  await pending;
  await new Promise(resolve => setImmediate(resolve));
  return cards;
}

test('download cards link only to assets present in the latest public release', async () => {
  const names = [
    'dexo-v0.2.5-darwin-arm64.tar.gz',
    'dexo-v0.2.5-linux-amd64.tar.gz',
    'dexo-v0.2.5-windows-arm64.zip',
  ];
  const cards = await render({ tag_name: 'v0.2.5', assets: names.map(name => ({ name })) });
  for (const [index, name] of names.entries()) {
    const link = cards[index].target.links[0];
    assert.equal(link.href, `https://github.com/GetDexo/dexo/releases/download/v0.2.5/${name}`);
    assert.match(link['aria-label'], /Download Dexo v0\.2\.5/);
    assert.equal(cards[index].target.links.length, 1);
  }
});

test('download cards keep release-page fallback on invalid or unavailable API results', async () => {
  for (const [release, ok] of [[{ tag_name: '../bad', assets: [] }, true], [{}, false]]) {
    const cards = await render(release, ok);
    for (const card of cards) assert.equal(card.target.links[0].href, 'https://github.com/GetDexo/dexo/releases/latest');
  }
});
