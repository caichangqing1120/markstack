cask "markstack" do
  arch arm: "arm64", intel: "amd64"

  version "1.2.0"
  sha256 arm:   "REPLACE_WITH_DARWIN_ARM64_ZIP_SHA256",
         intel: "REPLACE_WITH_DARWIN_AMD64_ZIP_SHA256"

  url "https://github.com/caichangqing1120/markstack/releases/download/v#{version}/markstack-#{version}-darwin-#{arch}.zip"
  name "MarkStack"
  name "墨栈"
  desc "Local-first, Chinese-first bilingual native Markdown editor (zero WebView)"
  homepage "https://github.com/caichangqing1120/markstack"

  depends_on macos: ">= :monterey"

  app "MarkStack.app"

  postflight do
    # Releases are currently ad-hoc signed (not Apple-notarized).
    # Remove the download quarantine flag so Finder opens MarkStack smoothly.
    system_command "/usr/bin/xattr",
                   args: ["-dr", "com.apple.quarantine", "#{appdir}/MarkStack.app"],
                   must_succeed: false
  end

  caveats <<~EOS
    MarkStack macOS builds are currently ad-hoc signed without an Apple Developer ID certificate.
    Verify checksums against SHA256SUMS on the GitHub release page before installing.
    If macOS still blocks launch, open System Settings -> Privacy & Security -> Open Anyway.
  EOS
end
