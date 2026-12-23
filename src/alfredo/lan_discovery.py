"""호스트 LAN mDNS 스캔.

matter-server는 docker 브리지 네트워크 안에 있어서, macOS에서는 호스트 Wi-Fi의
mDNS 광고를 보지 못한다(--network=host 미지원). 그래서 같은 탐색을 호스트 쪽에서
한 번 더 한다. 컨테이너 쪽 스캔(MatterGateway.discover)과 상호 보완 관계다:

    컨테이너 스캔 → compose 네트워크의 에뮬레이터
    호스트 스캔   → 실제 Wi-Fi/LAN의 실물 기기   ← 이 모듈

Matter 서비스 타입:
    _matterc._udp : 커미셔닝 대기(commissionable). TXT에 D/VP/CM/DN/DT 등이 실림
    _matter._tcp  : 이미 커미셔닝된 운영 노드. 인스턴스명이 <fabric>-<node_id>
"""

from __future__ import annotations

import asyncio
import logging
from typing import Any

from zeroconf import ServiceStateChange
from zeroconf.asyncio import AsyncServiceBrowser, AsyncServiceInfo, AsyncZeroconf

logger = logging.getLogger(__name__)

COMMISSIONABLE = "_matterc._udp.local."
OPERATIONAL = "_matter._tcp.local."


async def discover(timeout: float = 5.0) -> list[dict[str, Any]]:
    """호스트가 붙어 있는 네트워크에서 Matter 광고를 timeout 초간 수집한다."""
    names: list[tuple[str, str]] = []

    def on_change(
        zeroconf: Any, service_type: str, name: str, state_change: ServiceStateChange
    ) -> None:
        if state_change is ServiceStateChange.Added:
            names.append((service_type, name))

    azc = AsyncZeroconf()
    browser = AsyncServiceBrowser(
        azc.zeroconf, [COMMISSIONABLE, OPERATIONAL], handlers=[on_change]
    )
    try:
        await asyncio.sleep(timeout)
        devices = []
        for service_type, name in names:
            info = AsyncServiceInfo(service_type, name)
            if await info.async_request(azc.zeroconf, 3000):
                devices.append(_to_device(info, service_type))
        return devices
    finally:
        await browser.async_cancel()
        await azc.async_close()


def _to_device(info: AsyncServiceInfo, service_type: str) -> dict[str, Any]:
    txt = {
        k.decode(errors="replace"): (v.decode(errors="replace") if v else "")
        for k, v in (info.properties or {}).items()
        if isinstance(k, bytes)
    }
    vendor_id, product_id = _split_vp(txt.get("VP"))
    return {
        "source": "lan",
        "instance_name": info.name.removesuffix(f".{service_type}"),
        "host_name": info.server.rstrip(".") if info.server else None,
        "port": info.port,
        "long_discriminator": _as_int(txt.get("D")),
        "vendor_id": vendor_id,
        "product_id": product_id,
        "device_type": _as_int(txt.get("DT")),
        "device_name": txt.get("DN"),
        # _matter._tcp(운영 노드)는 CM을 안 싣는다 → 커미셔닝 모드 아님(0)
        "commissioning_mode": _as_int(txt.get("CM")) or 0,
        "addresses": info.parsed_addresses(),
    }


def _split_vp(vp: str | None) -> tuple[int | None, int | None]:
    """TXT의 VP="<vendorId>+<productId>" 파싱. productId는 생략될 수 있다."""
    if not vp:
        return None, None
    vendor, _, product = vp.partition("+")
    return _as_int(vendor), _as_int(product)


def _as_int(value: str | None) -> int | None:
    try:
        return int(value) if value else None
    except ValueError:
        return None


if __name__ == "__main__":  # python -m alfredo.lan_discovery
    import json

    logging.basicConfig(level=logging.INFO)
    print(json.dumps(asyncio.run(discover(8.0)), indent=2, ensure_ascii=False))
