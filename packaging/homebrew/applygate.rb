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
      url "https://github.com/Flurit/applygate/releases/download/v0.9.0/applygate_0.9.0_darwin_arm64.tar.gz"
      sha256 "cced2002f94d855e6741ed0c1a50d784b71b31bc803786b25e088a238e7c9de6"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.9.0/applygate_0.9.0_darwin_amd64.tar.gz"
      sha256 "92262cd64c79562c3f8c728ec45e5acec899e6d6ce1d496fa360a1f911fd2ece"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.9.0/applygate_0.9.0_linux_arm64.tar.gz"
      sha256 "2df80bc384b8469470957c4abe6bb24c43aa4c5fcc7e3bd1c65b311d85613b28"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.9.0/applygate_0.9.0_linux_amd64.tar.gz"
      sha256 "87530c4b7e26a32bc9c36c7384f2c0f38c07521daab577fd9e4bec8729dc7f05"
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
