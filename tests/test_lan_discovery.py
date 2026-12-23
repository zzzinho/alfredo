"""호스트 LAN 스캔 검증.

가짜 _matterc._udp 서비스를 실제로 mDNS에 띄우고 다시 찾아, 브라우저 사용법과
TXT 파싱(VP 분리, D/CM/DN/DT)이 맞는지 한 번에 본다.
"""

from __future__ import annotations

import socket

import pytest
from zeroconf import ServiceInfo
from zeroconf.asyncio import AsyncZeroconf

from alfredo import lan_discovery

INSTANCE = "ALFREDOTEST0001"


@pytest.fixture
async def published() -> None:
    azc = AsyncZeroconf()
    info = ServiceInfo(
        lan_discovery.COMMISSIONABLE,
        f"{INSTANCE}.{lan_discovery.COMMISSIONABLE}",
        addresses=[socket.inet_aton("127.0.0.1")],
        port=5540,
        properties={
            "D": "3840",
            "VP": "65521+32769",
            "CM": "1",
            "DN": "Fake Bulb",
            "DT": "257",
        },
        server="alfredo-test.local.",
    )
    await azc.async_register_service(info)
    yield
    await azc.async_unregister_service(info)
    await azc.async_close()


async def test_discover_finds_and_parses_advertisement(published: None) -> None:
    devices = await lan_discovery.discover(timeout=3.0)
    [dev] = [d for d in devices if d["instance_name"] == INSTANCE]

    assert dev["source"] == "lan"
    assert dev["long_discriminator"] == 3840
    assert dev["vendor_id"] == 65521
    assert dev["product_id"] == 32769
    assert dev["commissioning_mode"] == 1
    assert dev["device_name"] == "Fake Bulb"
    assert dev["device_type"] == 257
    assert dev["port"] == 5540
    assert dev["host_name"] == "alfredo-test.local"
    assert "127.0.0.1" in dev["addresses"]


def test_split_vp_handles_missing_product_id() -> None:
    assert lan_discovery._split_vp("65521+32769") == (65521, 32769)
    assert lan_discovery._split_vp("65521") == (65521, None)
    assert lan_discovery._split_vp(None) == (None, None)
    assert lan_discovery._split_vp("junk") == (None, None)
