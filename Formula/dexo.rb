class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-v0.2.34-darwin-arm64.tar.gz"
      sha256 "ccbaa025ae87c58038d69b468d82feff752c65846d3c14a04d0b0af13944d1be"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-v0.2.34-darwin-amd64.tar.gz"
      sha256 "47af5aa9082aeb99fa26a1468ea2be8aa6cc070e8068818c05f0cf114c5d00d3"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-v0.2.34-linux-arm64.tar.gz"
      sha256 "dd809ca26c41beb19b2238d3f2b9133e0414065399ed29aadc482955fdc7a96d"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-v0.2.34-linux-amd64.tar.gz"
      sha256 "f29e5963b805478db1530848cbc7bf66294dba240b33d1aa2192a101bb8c93d0"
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
