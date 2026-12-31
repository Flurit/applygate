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
      url "https://github.com/Flurit/applygate/releases/download/v0.12.1/applygate_0.12.1_darwin_arm64.tar.gz"
      sha256 "b4212d79f601a98d01cf1add70ad00fb59b20b81f23eb2793e25bed722518e55"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.12.1/applygate_0.12.1_darwin_amd64.tar.gz"
      sha256 "ca66514dc4fc53b080dfbc541eb0b46d850ed177e1536c7aa43e5c6ca92df7f1"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.12.1/applygate_0.12.1_linux_arm64.tar.gz"
      sha256 "5df77965aca9941dda6f15e0e38ad70c7e0888cc4d33b4a188d20e999bb16ddf"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.12.1/applygate_0.12.1_linux_amd64.tar.gz"
      sha256 "27f688892d484815f59cbde4584268c57416eb79297f9f7afa366c0f6274cc6a"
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
