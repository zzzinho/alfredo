"""기기 제어 REST 엔드포인트.

| Method | Path                      | 동작                       |
|--------|---------------------------|----------------------------|
| POST   | /devices/commission       | 페어링 코드로 커미셔닝     |
| GET    | /devices/discover         | 기기 탐색(컨테이너+호스트) |
| GET    | /devices                  | 커미셔닝된 노드 목록       |
| POST   | /devices/{node_id}/on     | OnOff On                   |
| POST   | /devices/{node_id}/off    | OnOff Off                  |
| GET    | /devices/{node_id}/state  | 현재 on/off 상태 조회      |
"""

from __future__ import annotations

import asyncio
import logging
from typing import Any, Awaitable, Callable

from fastapi import APIRouter, Depends, HTTPException

from .. import lan_discovery
from ..matter_gateway import MatterError, MatterGateway
from ..schemas import (
    CommissionRequest,
    CommissionResponse,
    DeviceState,
    DiscoveredDevice,
    NodeInfo,
)

logger = logging.getLogger(__name__)

router = APIRouter(prefix="/devices", tags=["devices"])

LanScan = Callable[[], Awaitable[list[dict[str, Any]]]]


def get_gateway() -> MatterGateway:
    """앱 lifespan에서 의존성 오버라이드로 실제 게이트웨이를 주입한다."""
    raise RuntimeError("MatterGateway 의존성이 설정되지 않았습니다")


def get_lan_scan() -> LanScan:
    """호스트 LAN 스캐너. 테스트에서 의존성 오버라이드로 교체한다."""
    return lan_discovery.discover


@router.post("/commission", response_model=CommissionResponse)
async def commission(
    body: CommissionRequest, gateway: MatterGateway = Depends(get_gateway)
) -> CommissionResponse:
    try:
        node_id = await gateway.commission(body.code)
    except MatterError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc
    return CommissionResponse(node_id=node_id)


@router.get("/discover", response_model=list[DiscoveredDevice])
async def discover(
    gateway: MatterGateway = Depends(get_gateway),
    lan_scan: LanScan = Depends(get_lan_scan),
) -> list[DiscoveredDevice]:
    """광고 중인 Matter 기기 목록(mDNS 스캔, 수 초 소요).

    두 스캔을 동시에 돌려 합친다 — 보는 범위가 서로 다르기 때문이다:
      server : matter-server가 보는 compose 네트워크 (에뮬레이터)
      lan    : 우리 호스트가 붙어 있는 실제 Wi-Fi/LAN (실물 기기)
    macOS Docker는 --network=host를 못 써서 한쪽이 다른 쪽을 대신하지 못한다.
    한쪽이 실패해도 나머지 결과는 돌려주고, 둘 다 실패할 때만 502.
    """
    scans = await asyncio.gather(
        gateway.discover(), lan_scan(), return_exceptions=True
    )

    found: dict[str, dict[str, Any]] = {}
    errors: list[str] = []
    for source, scan in zip(("server", "lan"), scans):
        if isinstance(scan, BaseException):
            logger.warning("%s 스캔 실패: %s", source, scan)
            errors.append(f"{source}: {scan}")
            continue
        for device in scan:
            # 호스트 네트워킹이 되는 환경에선 같은 기기가 양쪽에 잡힌다 → 먼저 본 쪽 유지
            found.setdefault(
                str(device.get("instance_name")), {"source": source, **device}
            )

    if len(errors) == len(scans):
        raise HTTPException(status_code=502, detail="; ".join(errors))
    return [DiscoveredDevice(**d) for d in found.values()]


@router.get("", response_model=list[NodeInfo])
async def list_devices(gateway: MatterGateway = Depends(get_gateway)) -> list[NodeInfo]:
    try:
        nodes = await gateway.list_nodes()
    except MatterError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc
    return [NodeInfo(**n) for n in nodes]


@router.post("/{node_id}/on", status_code=204)
async def turn_on(node_id: int, gateway: MatterGateway = Depends(get_gateway)) -> None:
    try:
        await gateway.turn_on(node_id)
    except MatterError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc


@router.post("/{node_id}/off", status_code=204)
async def turn_off(node_id: int, gateway: MatterGateway = Depends(get_gateway)) -> None:
    try:
        await gateway.turn_off(node_id)
    except MatterError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc


@router.get("/{node_id}/state", response_model=DeviceState)
async def get_state(
    node_id: int, gateway: MatterGateway = Depends(get_gateway)
) -> DeviceState:
    try:
        on = await gateway.get_state(node_id)
    except MatterError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc
    return DeviceState(node_id=node_id, on=on)
