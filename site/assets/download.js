(function () {
  var cards = document.querySelectorAll('[data-release-platform]');
  if (!cards.length) return;

  var architectures = { darwin: ['arm64', 'amd64'], linux: ['amd64', 'arm64'], windows: ['amd64', 'arm64'] };
  var labels = { arm64: 'ARM64', amd64: 'Intel / AMD' };
  var endpoint = 'https://api.github.com/repos/GetDexo/dexo/releases/latest';
  fetch(endpoint, { headers: { Accept: 'application/vnd.github+json' } })
    .then(function (response) { if (!response.ok) throw new Error('release unavailable'); return response.json(); })
    .then(function (release) {
      if (!/^v\d+\.\d+\.\d+$/.test(release.tag_name) || !Array.isArray(release.assets)) return;
      var assets = new Set(release.assets.map(function (asset) { return asset.name; }));
      cards.forEach(function (card) {
        var os = card.getAttribute('data-release-platform');
        if (!architectures[os]) return;
        var links = [];
        architectures[os].forEach(function (arch) {
          var name = 'dexo-' + release.tag_name + '-' + os + '-' + arch + (os === 'windows' ? '.zip' : '.tar.gz');
          if (!assets.has(name)) return;
          var link = document.createElement('a');
          link.href = 'https://github.com/GetDexo/dexo/releases/download/' + release.tag_name + '/' + name;
          link.textContent = labels[arch] + ' ↗';
          link.setAttribute('aria-label', 'Download Dexo ' + release.tag_name + ' for ' + os + ' ' + arch);
          links.push(link);
        });
        if (!links.length) return;
        var target = card.querySelector('[data-release-links]');
        target.replaceChildren.apply(target, links);
      });
    })
    .catch(function () { /* Keep the GitHub release-page links when the API is unavailable. */ });
})();
