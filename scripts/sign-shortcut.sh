#!/bin/bash
# shortcut/device.plist 를 검사하고 서명해 web/static/alfredo.shortcut 에 쓴다. Mac 에서만 돈다.
# 서명할 때 파일 사본이 Apple 로 간다. 그래서 주소나 토큰이 있으면 멈춘다.
# 서명에는 시각이 들어가므로 원본이 같아도 결과 파일은 돌릴 때마다 다르다.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
source_plist=$root/shortcut/device.plist
signed=$root/web/static/alfredo.shortcut

fail() {
	echo "sign-shortcut: $*" >&2
	exit 1
}

[[ $(uname) == Darwin ]] || fail "Mac 에서만 서명할 수 있습니다"
command -v shortcuts >/dev/null || fail "shortcuts 명령이 없습니다 (macOS 12 이상 필요)"
plutil -lint -s "$source_plist" || fail "plist 형식이 틀렸습니다: $source_plist"

expect() {
	local actual
	actual=$(plutil -extract "$1" raw -o - "$source_plist") || fail "$1 값이 없습니다"
	[[ $actual == "$2" ]] || fail "$1 은 '$2' 이어야 합니다"
}
expect WFWorkflowImportQuestions 1
expect WFWorkflowImportQuestions.0.ActionIndex 0
expect WFWorkflowImportQuestions.0.DefaultValue ""
expect WFWorkflowActions.0.WFWorkflowActionParameters.WFTextActionText REPLACE_ME

xml=$(plutil -convert xml1 -o - "$source_plist")

# 글 속의 변수 자리(U+FFFC)는 글자 위치로 적혀 있다. 글만 고치면 변수가 빠진 채 서명되고 실행할 때에야 드러난다.
perl -Mutf8 -CSD -0777 -ne '
	while (m{<key>attachmentsByRange</key>\s*(.*?)<key>string</key>\s*<string>(.*?)</string>}gs) {
		my ($ranges, $text) = ($1, $2);
		my $want = join ",", grep { substr($text, $_, 1) eq "\x{FFFC}" } 0 .. length($text) - 1;
		my $have = join ",", sort { $a <=> $b } $ranges =~ /<key>\{(\d+), 1\}/g;
		$want eq $have or die "$text: 변수가 $want 에 있는데 $have 로 적혀 있습니다\n";
	}
' <<<"$xml" || fail "변수 위치가 글과 맞지 않습니다"
other_urls=$(grep -Eo 'https?://[^<"[:space:]]+' <<<"$xml" | grep -Fxv -e http://www.apple.com/DTDs/PropertyList-1.0.dtd || true)
[[ -z $other_urls ]] || fail "주소가 있습니다: $other_urls"
for private in "$(id -un)" "$(id -F)" "$(scutil --get LocalHostName 2>/dev/null || true)" alfredo; do
	[[ -z $private ]] || ! grep -Fqi -- "$private" <<<"${xml//X-Alfredo-Token/}" || fail "원본에 '$private' 가 있습니다"
done

work=$(mktemp -d "${TMPDIR:-/tmp}/sign-shortcut.XXXXXX")
trap 'rm -rf "$work" "$signed.tmp"' EXIT
cp "$source_plist" "$work/device.shortcut"
shortcuts sign --mode anyone --input "$work/device.shortcut" --output "$work/signed.shortcut"
[[ $(head -c 4 "$work/signed.shortcut") == AEA1 ]] || fail "서명된 파일이 아닙니다"

# 서명 도구는 0600 으로 쓴다. 같은 폴더에서 이름을 바꿔 반쯤 쓴 파일이 남지 않게 한다.
install -m 644 "$work/signed.shortcut" "$signed.tmp"
mv -f "$signed.tmp" "$signed"
shasum -a 256 "$signed"
