# Published as Formula/applygate.rb in Flurit/homebrew-tap (brew install Flurit/tap/applygate).
# Keep the two in step: the tap's copy replaces these first three lines with a one-line source note.
#
# It installs the signed release binaries (macOS and Linux, amd64 and arm64).
# Homebrew checks the sha256 below, which catches corruption; the cosign
# signature on checksums.txt (see the README) is what protects against a
# tampered release, and is not checked by Homebrew.
#
# To update for a release: bump the version in the four URLs, then copy each archive's sha256 from
# the release's checksums.txt.
class Applygate < Formula
  desc "Deterministic local pre-apply gate for Terraform and OpenTofu"
  homepage "https://github.com/Flurit/applygate"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.11.1/applygate_0.11.1_darwin_arm64.tar.gz"
      sha256 "d205fad46447a8b5c908090907e20466ed454b377377ce3789686338c57baed4"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.11.1/applygate_0.11.1_darwin_amd64.tar.gz"
      sha256 "3f9a35df05998ffeb6b2fe2a93ece848294e27cabfafec72fed96074dddfddfa"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.11.1/applygate_0.11.1_linux_arm64.tar.gz"
      sha256 "2458ed17ce3401673e797be215080b42761f2d855cda2576ceac1874c9b95acb"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.11.1/applygate_0.11.1_linux_amd64.tar.gz"
      sha256 "951751bc8392649e2c63a2112bf760436efc51239c3ed92745d9d9ee546ae25a"
    end
  end

  def install
    bin.install "applygate"
  end

  def caveats
    <<~EOS
      Install the hook into your agent with:
        applygate init
      then check it with:
        applygate doctor
      `applygate init` edits ~/.claude/settings.json and ~/.codex/hooks.json
      at user scope; `applygate init --scope project` keeps it in one repository.
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/applygate version")
    assert_match "exact expectation", shell_output("#{bin}/applygate selftest")
  end
end
