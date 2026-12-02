# Homebrew formula for the Workkeel 3 Go CLI. DRAFT (WOR-12 9b).
#
# This file is not in any tap and is not published. There is no Workkeel tap
# repository and no v3.0.0 tag yet. The sha256 below is a placeholder of
# zeros, so `brew install` fails its checksum until a maintainer replaces it
# with the digest of the published v3.0.0 source archive. See
# docs/operations/release-packaging.md before using it.
class Workkeel < Formula
  desc "Repository-native task coordination for coding agents"
  homepage "https://github.com/zsz1210/workkeel"
  url "https://github.com/zsz1210/workkeel/archive/refs/tags/v3.0.0.tar.gz"
  sha256 "0000000000000000000000000000000000000000000000000000000000000000"
  license "MIT"
  head "https://github.com/zsz1210/workkeel.git", branch: "main"

  depends_on "go" => :build

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w"), "./cmd/workkeel"
  end

  test do
    assert_equal "3.0.0", shell_output("#{bin}/workkeel version").strip
    system "git", "init", "-q", testpath/"project"
    output = shell_output("#{bin}/workkeel start #{testpath}/project")
    assert_match "workkeel.start/v1", output
  end
end
