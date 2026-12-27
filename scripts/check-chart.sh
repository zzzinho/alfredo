#!/bin/sh
# deploy/alfredo 를 여러 값으로 렌더링해 확인한다. 클러스터에는 접속하지 않는다.
set -u
cd "$(dirname "$0")/.."
failed=0

render() {
  helm template alfredo deploy/alfredo --set image=registry.example.com/alfredo:test,primaryInterface=eth0 \
    --set-json 'ingressFrom=[{"podSelector":{}}]' "$@" 2>&1
}

# check <이름> <있어야 할 글|!없어야 할 글>... -- <helm 인자>...
check() {
  name=$1; shift
  wants=
  while [ "$1" != -- ]; do wants="$wants$1
"; shift; done
  shift
  out=$(render "$@")
  bad=$(printf %s "$wants" | while IFS= read -r want; do
    if [ "${want#!}" = "$want" ]; then
      printf '%s\n' "$out" | grep -F -- "$want" >/dev/null || echo "  없음: $want"
    elif printf '%s\n' "$out" | grep -F -- "${want#!}" >/dev/null; then
      echo "  있으면 안 됨: ${want#!}"
    fi
  done)
  if [ -n "$bad" ]; then failed=1; echo "FAIL $name"; echo "$bad"; else echo "ok   $name"; fi
}

peer='database.egressTo=[{"podSelector":{"matchLabels":{"app":"postgres"}}}]'
public=publicUrl=https://alfredo-api.example.com

check '기본값은 파일 저장이고 앱은 하나' 'type: Recreate' 'claimName: alfredo-data' '!RollingUpdate' '!  egress:' '!ALFREDO_DATABASE_URL' '!/readyz' --
check '파일 저장은 앱을 0으로 내릴 수 있다' 'replicas: 0' 'type: Recreate' -- --set replicas=0
check '파일 저장에 publicUrl 을 쓰면 서명 키는 볼륨에 둔다' ALFREDO_PUBLIC_URL '!ALFREDO_SIGNING_KEY_FILE' '!fsGroup' -- --set $public
check 'Postgres 는 새 앱이 준비된 뒤 옛 앱을 끝내고 데이터 볼륨을 붙이지 않는다' \
  'maxUnavailable: 0' 'path: /readyz' 'path: /healthz' 'key: ALFREDO_STORE_KEY' 'app: postgres' 'k8s-app: kube-dns' \
  '!claimName: alfredo-data' '!ALFREDO_DATA_DIR' '!ALFREDO_SIGNING_KEY_FILE' -- --set database.secretName=pg --set-json "$peer"
check 'Postgres 를 써도 되돌릴 때 쓸 볼륨은 남긴다' 'name: alfredo-data' -- --set database.secretName=pg --set-json "$peer"
check 'Postgres 와 publicUrl 을 함께 쓰면 서명 키를 앱 사용자만 읽는다' \
  'replicas: 2' ALFREDO_SIGNING_KEY_FILE 'defaultMode: 0440' 'fsGroup: 1000' -- \
  --set database.secretName=pg,replicas=2,$public --set-json "$peer"
check 'dnsTo 가 비면 DNS 를 열지 않고 hostAliases 를 쓴다' 'hostAliases:' '!port: 53' '!kube-dns' -- \
  --set database.secretName=pg --set-json "$peer" --set-json 'database.dnsTo=[]' \
  --set-json 'database.hostAliases=[{"ip":"192.0.2.10","hostnames":["postgres.example.com"]}]'

check '파일 저장으로 앱 둘은 거부' 'Error:' 'replicas must be 0 or 1' -- --set replicas=2
check '숫자가 아닌 앱 수는 거부' 'Error:' 'replicas must be a whole number' -- --set replicas=two
check '음수인 앱 수는 거부' 'Error:' 'replicas must be a whole number' -- --set replicas=-1
check 'egressTo 없는 Postgres 는 거부' 'Error:' 'database.egressTo must be set' -- --set database.secretName=pg
check 'ingressFrom 이 비면 거부' 'Error:' 'ingressFrom must be set' -- --set-json 'ingressFrom=[]'

exit $failed
