class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.12/dexo-v0.2.12-darwin-arm64.tar.gz"
      sha256 "acdf8438a7339edad5942e300a32a719a00e938cc46355419ff4b8b1503a57a9"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.12/dexo-v0.2.12-darwin-amd64.tar.gz"
      sha256 "167d8ef47f3bd5bd8e9cddcd81826eb05d73993f4545fbdb68b12f78c7aa177f"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.12/dexo-v0.2.12-linux-arm64.tar.gz"
      sha256 "87b729155582474f0bf20afe95b162e5706df474500d91f957315bbb3b4390be"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.12/dexo-v0.2.12-linux-amd64.tar.gz"
      sha256 "5bc8b031a511055e5a6fe0a7e5df9f52c14ae9e5e71604b7819c87bc77feae61"
    end
  end

  def install
    # Homebrew may preserve or strip the single top-level archive directory.
    archive_root = buildpath.glob("dexo-v#{version}-*").find(&:directory?) || buildpath
    bin.install archive_root/"dxo", archive_root/"dexo-desktop",
                archive_root/"dexo-native-host", archive_root/"dexo-host-install"
    pkgshare.install archive_root/"README.md", archive_root/"PRIVACY.md",
                     archive_root/"LICENSE", archive_root/"docs",
                     archive_root/"extensions", archive_root/"third_party"
  end

  def caveats
    <<~EOS
      Run `dxo doctor`, then `dxo ui` or `dexo-desktop`.
      Install yt-dlp and FFmpeg separately for site and audio downloads.
      After installing a browser extension, register its native host with
      `dexo-host-install -host #{opt_bin}/dexo-native-host` and the actual
      `-chrome-id`, `-edge-id`, or `-firefox` option. See:
      https://github.com/GetDexo/dexo/blob/main/packaging/homebrew/README.md
      Manage this installation with Homebrew; do not run dexo-install on it.
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/dxo version")
    assert_path_exists bin/"dexo-desktop"
    assert_path_exists bin/"dexo-native-host"
    assert_path_exists bin/"dexo-host-install"
  end
end
