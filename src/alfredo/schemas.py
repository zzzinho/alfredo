"""REST 요청/응답 Pydantic 모델."""

from __future__ import annotations

from pydantic import BaseModel, Field


class CommissionRequest(BaseModel):
    code: str = Field(
        ...,
        description="QR 코드(MT:...) 또는 수동 페어링 코드(예: 34970112332)",
        min_length=1,
    )


class NodeInfo(BaseModel):
    node_id: int
    available: bool = False


class CommissionResponse(BaseModel):
    node_id: int


class DeviceState(BaseModel):
    node_id: int
    on: bool


class DiscoveredDevice(BaseModel):
    """커미셔닝 대기 중인(아직 미등록) 기기의 mDNS 광고 정보.

    long_discriminator 는 페어링 코드 없이 commission_on_network 로 붙을 때 쓴다.
    source 는 어느 스캔이 찾았는지 — "server"(matter-server 컨테이너 네트워크) 또는
    "lan"(우리 호스트가 붙어 있는 실제 네트워크).
    """

    source: str
    instance_name: str | None = None
    host_name: str | None = None
    port: int | None = None
    long_discriminator: int | None = None
    vendor_id: int | None = None
    product_id: int | None = None
    device_type: int | None = None
    device_name: str | None = None
    commissioning_mode: int | None = None
    addresses: list[str] = []
