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
      url "https://github.com/Flurit/applygate/releases/download/v0.9.1/applygate_0.9.1_darwin_arm64.tar.gz"
      sha256 "4a549597bd8afb1d6c0de671a1e090ce62a2be90cda78e0fc22390cc187e36f2"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.9.1/applygate_0.9.1_darwin_amd64.tar.gz"
      sha256 "810b1b45cc42cbf1f110dce65df936adf882d3de3f1192ae789a49e526fb51dd"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Flurit/applygate/releases/download/v0.9.1/applygate_0.9.1_linux_arm64.tar.gz"
      sha256 "3b2011d4992a76e08e8483cacc7a38c1bd7ec4fe0005762ae7d9c76374e2c763"
    end
    on_intel do
      url "https://github.com/Flurit/applygate/releases/download/v0.9.1/applygate_0.9.1_linux_amd64.tar.gz"
      sha256 "df1458810dc45a2f81579f35046248f6e799dedfc3a64dbbd428577a59b55289"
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
