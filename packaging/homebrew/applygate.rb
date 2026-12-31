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
      url "https://github.com/Flurit/applygate/releases/download/v0.12.0/applygate_0.12.0_darwin_arm64.tar.gz"
      sha256 "c95765f27e5325092006e606eafb4adcd1f1ad8a18f8b8c70b4534b87f95db36"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.12.0/applygate_0.12.0_darwin_amd64.tar.gz"
      sha256 "2f412f619ccd2c5370ed165d1c81c92944e97ba6609ef1cc92c69a8692787e00"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.12.0/applygate_0.12.0_linux_arm64.tar.gz"
      sha256 "67561b9ffa3c4e7881050c5db9a21ee80ad5e5478860ab38cfb6b73b083f1748"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.12.0/applygate_0.12.0_linux_amd64.tar.gz"
      sha256 "d10708cc29e3ced2e5ce27f0d4ba77fe9f555f97ec084142cb270b3d598505bb"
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
