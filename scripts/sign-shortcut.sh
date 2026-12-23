#!/bin/bash
# shortcut/device.plist 를 검사하고 서명해 web/static/alfredo.shortcut 에 쓴다. Mac 에서만 돈다.
# 서명할 때 파일 사본이 Apple 로 간다. 그래서 자리 표시 값이 아닌 주소나 토큰이 있으면 멈춘다.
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
placeholder_url=http://example.local:8090
expect WFWorkflowImportQuestions 2
expect WFWorkflowImportQuestions.0.ActionIndex 0
expect WFWorkflowImportQuestions.0.DefaultValue "$placeholder_url"
expect WFWorkflowImportQuestions.1.ActionIndex 1
expect WFWorkflowImportQuestions.1.DefaultValue ""
expect WFWorkflowActions.0.WFWorkflowActionParameters.WFTextActionText "$placeholder_url"
expect WFWorkflowActions.1.WFWorkflowActionParameters.WFTextActionText REPLACE_ME

xml=$(plutil -convert xml1 -o - "$source_plist")
other_urls=$(grep -Eo 'https?://[^<"[:space:]]+' <<<"$xml" | grep -Fxv -e "$placeholder_url" -e http://www.apple.com/DTDs/PropertyList-1.0.dtd || true)
[[ -z $other_urls ]] || fail "자리 표시가 아닌 주소가 있습니다: $other_urls"
for private in "$(id -un)" "$(id -F)" "$(scutil --get LocalHostName 2>/dev/null || true)" alfredo; do
	[[ -z $private ]] || ! grep -Fqi -- "$private" <<<"$xml" || fail "원본에 '$private' 가 있습니다"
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
