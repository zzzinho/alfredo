#!/bin/bash
# shortcut/ 의 원본을 검사하고 서명해 web/static 에 쓴다. Mac 에서만 돈다.
#   device.plist → alfredo.shortcut
#   power.plist  → alfredo-on.shortcut, alfredo-off.shortcut
# 서명할 때 파일 사본이 Apple 로 간다. 그래서 주소나 토큰이 있으면 멈춘다.
# 서명에는 시각이 들어가므로 원본이 같아도 결과 파일은 돌릴 때마다 다르다.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
static=$root/web/static

fail() {
	echo "sign-shortcut: $*" >&2
	exit 1
}

[[ $(uname) == Darwin ]] || fail "Mac 에서만 서명할 수 있습니다"
command -v shortcuts >/dev/null || fail "shortcuts 명령이 없습니다 (macOS 12 이상 필요)"

work=$(mktemp -d "${TMPDIR:-/tmp}/sign-shortcut.XXXXXX")
trap 'rm -rf "$work" "$static"/*.shortcut.tmp' EXIT

expect() { # 파일 키 값
	local actual
	actual=$(plutil -extract "$2" raw -o - "$1") || fail "$1: $2 값이 없습니다"
	[[ $actual == "$3" ]] || fail "$1: $2 은 '$3' 이어야 합니다"
}

check() { # 파일 가져오기_질문_수
	local plist=$1 questions=$2 i xml other_urls private
	plutil -lint -s "$plist" || fail "plist 형식이 틀렸습니다: $plist"

	# 질문 i 의 답은 i 번째 동작인 텍스트에 들어간다.
	expect "$plist" WFWorkflowImportQuestions "$questions"
	for ((i = 0; i < questions; i++)); do
		expect "$plist" "WFWorkflowImportQuestions.$i.ActionIndex" "$i"
		expect "$plist" "WFWorkflowImportQuestions.$i.DefaultValue" ""
		expect "$plist" "WFWorkflowActions.$i.WFWorkflowActionParameters.WFTextActionText" REPLACE_ME
	done

	xml=$(plutil -convert xml1 -o - "$plist")

	# 글 속의 변수 자리(U+FFFC)는 글자 위치로 적혀 있다. 글만 고치면 변수가 빠진 채 서명되고 실행할 때에야 드러난다.
	perl -Mutf8 -CSD -0777 -ne '
		while (m{<key>attachmentsByRange</key>\s*(.*?)<key>string</key>\s*<string>(.*?)</string>}gs) {
			my ($ranges, $text) = ($1, $2);
			my $want = join ",", grep { substr($text, $_, 1) eq "\x{FFFC}" } 0 .. length($text) - 1;
			my $have = join ",", sort { $a <=> $b } $ranges =~ /<key>\{(\d+), 1\}/g;
			$want eq $have or die "$text: 변수가 $want 에 있는데 $have 로 적혀 있습니다\n";
		}
	' <<<"$xml" || fail "$plist: 변수 위치가 글과 맞지 않습니다"
	other_urls=$(grep -Eo 'https?://[^<"[:space:]]+' <<<"$xml" | grep -Fxv -e http://www.apple.com/DTDs/PropertyList-1.0.dtd || true)
	[[ -z $other_urls ]] || fail "$plist: 주소가 있습니다: $other_urls"
	for private in "$(id -un)" "$(id -F)" "$(scutil --get LocalHostName 2>/dev/null || true)" alfredo; do
		[[ -z $private ]] || ! grep -Fqi -- "$private" <<<"${xml//X-Alfredo-Token/}" || fail "$plist: 원본에 '$private' 가 있습니다"
	done
}

power() { # 파일 동작 이름
	local prompts
	sed -e "s/POWER_ACTION/$2/" -e "s/POWER_NAME/$3/" "$root/shortcut/power.plist" >"$1"
	check "$1" 2
	[[ $(grep -c "<string>$2</string>" "$1") == 1 ]] || fail "power.plist: POWER_ACTION 은 한 번만 있어야 합니다"
	# 잠긴 화면에서 자동화로 돌므로 답을 기다리는 동작이 있으면 멈춘 채 끝나지 않는다.
	prompts=$(grep -Eo 'is\.workflow\.actions\.(ask|alert|choosefrom[a-z]+|showresult|previewdocument)' "$1" || true)
	[[ -z $prompts ]] || fail "power.plist: 화면을 띄우는 동작이 있습니다: $prompts"
}

# 셋을 모두 검사한 뒤에 서명한다.
cp "$root/shortcut/device.plist" "$work/alfredo.shortcut"
check "$work/alfredo.shortcut" 1
power "$work/alfredo-on.shortcut" on '기기 켜기'
power "$work/alfredo-off.shortcut" off '기기 끄기'

names=(alfredo alfredo-on alfredo-off)
for name in "${names[@]}"; do
	shortcuts sign --mode anyone --input "$work/$name.shortcut" --output "$work/$name.signed.shortcut"
	[[ $(head -c 4 "$work/$name.signed.shortcut") == AEA1 ]] || fail "서명된 파일이 아닙니다: $name"
done

# 서명 도구는 0600 으로 쓴다. 같은 폴더에서 이름을 바꿔 반쯤 쓴 파일이 남지 않게 한다.
for name in "${names[@]}"; do
	install -m 644 "$work/$name.signed.shortcut" "$static/$name.shortcut.tmp"
	mv -f "$static/$name.shortcut.tmp" "$static/$name.shortcut"
	shasum -a 256 "$static/$name.shortcut"
done
