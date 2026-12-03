# Homebrew formula for the Workkeel 3 Go CLI. DRAFT (WOR-12 9b).
#
# This file is not in any tap and is not published. There is no Workkeel tap
# repository. The v3.0.0 tag exists, but the sha256 below is still a
# placeholder of zeros, so `brew install` fails its checksum until a maintainer
# replaces it with the digest of the v3.0.0 source archive. Do not install from
# this draft. See docs/operations/release-packaging.md.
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
