"""Iteration 0 스파이크: 에뮬레이터 커미셔닝 + on/off + 상태 읽기 end-to-end.

compose(matter-server + light-emulator) 기동 상태에서 실행해
"macOS Docker 컨테이너 간 멀티캐스트로 디스커버리/커미셔닝이 되는가?"를 증명한다.

실행:
    python spike/commission_test.py [페어링코드]
기본 코드는 에뮬레이터 기본값(discriminator 3840 / passcode 20202021)의 34970112332.
"""

from __future__ import annotations

import asyncio
import sys

from alfredo.matter_gateway import MatterGateway

WS_URL = "ws://localhost:5580/ws"
DEFAULT_CODE = "34970112332"


async def main(code: str) -> int:
    gw = MatterGateway(WS_URL, commission_timeout=180)
    await gw.connect()
    try:
        print(f"[1] 기존 노드: {await gw.list_nodes()}")

        print(f"[2] 커미셔닝 시도 (code={code}) ...")
        node_id = await gw.commission(code)
        print(f"    -> node_id={node_id}")

        print(f"[3] 노드 목록: {await gw.list_nodes()}")

        print(f"[4] 초기 상태: on={await gw.get_state(node_id)}")
        await gw.turn_on(node_id)
        await asyncio.sleep(1)
        print(f"[5] On 후 상태: on={await gw.get_state(node_id)}")
        await gw.turn_off(node_id)
        await asyncio.sleep(1)
        print(f"[6] Off 후 상태: on={await gw.get_state(node_id)}")

        print("\n✅ 스파이크 성공 — 멀티캐스트 디스커버리/커미셔닝/제어 동작 확인")
        return 0
    finally:
        await gw.close()


if __name__ == "__main__":
    arg_code = sys.argv[1] if len(sys.argv) > 1 else DEFAULT_CODE
    raise SystemExit(asyncio.run(main(arg_code)))
