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
      url "https://github.com/Flurit/applygate/releases/download/v0.11.0/applygate_0.11.0_darwin_arm64.tar.gz"
      sha256 "f12cff3bd4d3da5aa1d9648d37dc10aa94e03a62ea1cbf727a87d174fede1cd0"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.11.0/applygate_0.11.0_darwin_amd64.tar.gz"
      sha256 "c67e57857abde033e6b733bff07dec23a3c6a39f10ae7bfbd65956d672e1e4e0"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.11.0/applygate_0.11.0_linux_arm64.tar.gz"
      sha256 "b82fdda25db834a75b2963c0f8488a03227a320987bbb95222627994198fb59e"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.11.0/applygate_0.11.0_linux_amd64.tar.gz"
      sha256 "ed69cd9ca0f10359c83590d8f8790331e1a6e1075418517b225011458ba50165"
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
