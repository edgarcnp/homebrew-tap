cask "font-maple-mono-normal-nl-nf-mono" do
  version "8.0-beta.4"
  sha256 "ba5a2f8199127d55f34e368155aae3920821072122716a5b7090d73fc99a9853"

  url "https://github.com/subframe7536/maple-font/releases/download/v#{version}/MapleMonoNormalNL-NFMono-unhinted.zip"
  name "Maple Mono Normal NL NFMono"
  homepage "https://font.subf.dev/en/"

  # The NFMono variant only exists in the upstream 8.x line, which is still a
  # prerelease, so this cask is pinned by hand until 8.0 ships stable.
  livecheck do
    skip "pinned to the upstream prerelease; see the caveats"
  end

  depends_on :linux

  font "MapleMonoNormalNL-NFM-Bold.ttf"
  font "MapleMonoNormalNL-NFM-BoldItalic.ttf"
  font "MapleMonoNormalNL-NFM-ExtraBold.ttf"
  font "MapleMonoNormalNL-NFM-ExtraBoldItalic.ttf"
  font "MapleMonoNormalNL-NFM-ExtraLight.ttf"
  font "MapleMonoNormalNL-NFM-ExtraLightItalic.ttf"
  font "MapleMonoNormalNL-NFM-Italic.ttf"
  font "MapleMonoNormalNL-NFM-Light.ttf"
  font "MapleMonoNormalNL-NFM-LightItalic.ttf"
  font "MapleMonoNormalNL-NFM-Medium.ttf"
  font "MapleMonoNormalNL-NFM-MediumItalic.ttf"
  font "MapleMonoNormalNL-NFM-Regular.ttf"
  font "MapleMonoNormalNL-NFM-SemiBold.ttf"
  font "MapleMonoNormalNL-NFM-SemiBoldItalic.ttf"
  font "MapleMonoNormalNL-NFM-Thin.ttf"
  font "MapleMonoNormalNL-NFM-ThinItalic.ttf"

  caveats <<~EOS
    This cask is pinned to an upstream prerelease. The NFMono variant of Maple
    Mono only exists in the 8.x line, which upstream has not shipped stable yet,
    so this build does not follow upstream releases.

    Once 8.0 ships stable the pin moves with it and this caveat goes away. Until
    then the cask is re-pinned by hand and can lag behind upstream. For the
    stable 7.x variants use Homebrew's own casks, for example
    `brew install --cask font-maple-mono-normal-nl-nf`.
  EOS
end
