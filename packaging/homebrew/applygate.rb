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
      url "https://github.com/Flurit/applygate/releases/download/v0.10.0/applygate_0.10.0_darwin_arm64.tar.gz"
      sha256 "0a63719e471d4d7800af56db2316719dd3bbf7243077c40045b8f8513202e145"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.10.0/applygate_0.10.0_darwin_amd64.tar.gz"
      sha256 "27b7ea48d2c0432097bf21bfa55da8febc23f40db205b15ae5e04fce9eadf2c4"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.10.0/applygate_0.10.0_linux_arm64.tar.gz"
      sha256 "48405f35f90b70f1d840eb3016eb449c7acb327271c9a0708ae383242b8e0dd6"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.10.0/applygate_0.10.0_linux_amd64.tar.gz"
      sha256 "0e159000fe5cd4d28848e244ef28ff17c521884f6701f22947d50c8dba5c5986"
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
