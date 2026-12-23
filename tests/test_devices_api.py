"""REST 엔드포인트 유닛 테스트.

MatterGateway를 가짜 구현으로 갈아끼워(의존성 오버라이드) 라우팅/직렬화/에러
매핑만 검증한다. 실제 Matter 통신은 end-to-end 절차(README)에서 수동 확인.
"""

from __future__ import annotations

import pytest
from fastapi.testclient import TestClient

from alfredo.main import app
from alfredo.matter_gateway import MatterError
from alfredo.routers import devices


class FakeGateway:
    """node 1개를 가진 인메모리 가짜 게이트웨이."""

    def __init__(self) -> None:
        self.nodes: dict[int, bool] = {}
        self.fail = False

    async def commission(self, code: str) -> int:
        if self.fail:
            raise MatterError("커미셔닝 실패", error_code=1)
        node_id = 10
        self.nodes[node_id] = False
        return node_id

    async def discover(self) -> list[dict]:
        if self.fail:
            raise MatterError("디스커버리 실패", error_code=3)
        return [
            {
                "instance_name": "ABCD1234",
                "host_name": "ABCD.local",
                "long_discriminator": 3840,
                "vendor_id": 65521,
                "addresses": ["fd11:a1f0:d000::2"],
                "rotating_id": None,  # 스키마에 없는 필드는 무시되어야 한다
            }
        ]

    async def list_nodes(self) -> list[dict]:
        return [{"node_id": nid, "available": True} for nid in self.nodes]

    async def turn_on(self, node_id: int) -> None:
        self._require(node_id)
        self.nodes[node_id] = True

    async def turn_off(self, node_id: int) -> None:
        self._require(node_id)
        self.nodes[node_id] = False

    async def get_state(self, node_id: int) -> bool:
        self._require(node_id)
        return self.nodes[node_id]

    def _require(self, node_id: int) -> None:
        if node_id not in self.nodes:
            raise MatterError(f"노드 {node_id} 없음", error_code=2)


@pytest.fixture
def fake() -> FakeGateway:
    return FakeGateway()


class FakeLanScan:
    """호스트 LAN 스캐너 대역. 실제 mDNS를 타지 않는다."""

    def __init__(self) -> None:
        self.devices: list[dict] = []
        self.fail = False

    async def __call__(self) -> list[dict]:
        if self.fail:
            raise OSError("mDNS 소켓 열기 실패")
        return self.devices


@pytest.fixture
def lan() -> FakeLanScan:
    return FakeLanScan()


@pytest.fixture
def client(fake: FakeGateway, lan: FakeLanScan) -> TestClient:
    app.dependency_overrides[devices.get_gateway] = lambda: fake
    app.dependency_overrides[devices.get_lan_scan] = lambda: lan
    yield TestClient(app)
    app.dependency_overrides.clear()


def test_commission_returns_node_id(client: TestClient) -> None:
    resp = client.post("/devices/commission", json={"code": "34970112332"})
    assert resp.status_code == 200
    assert resp.json() == {"node_id": 10}


def test_commission_missing_code_is_422(client: TestClient) -> None:
    resp = client.post("/devices/commission", json={})
    assert resp.status_code == 422


def test_commission_failure_maps_to_502(client: TestClient, fake: FakeGateway) -> None:
    fake.fail = True
    resp = client.post("/devices/commission", json={"code": "bad"})
    assert resp.status_code == 502
    assert "실패" in resp.json()["detail"]


def test_on_off_state_roundtrip(client: TestClient) -> None:
    node_id = client.post("/devices/commission", json={"code": "x"}).json()["node_id"]

    assert client.get(f"/devices/{node_id}/state").json() == {
        "node_id": node_id,
        "on": False,
    }

    assert client.post(f"/devices/{node_id}/on").status_code == 204
    assert client.get(f"/devices/{node_id}/state").json()["on"] is True

    assert client.post(f"/devices/{node_id}/off").status_code == 204
    assert client.get(f"/devices/{node_id}/state").json()["on"] is False


def test_list_devices(client: TestClient) -> None:
    client.post("/devices/commission", json={"code": "x"})
    resp = client.get("/devices")
    assert resp.status_code == 200
    assert resp.json() == [{"node_id": 10, "available": True}]


def test_command_on_unknown_node_is_502(client: TestClient) -> None:
    resp = client.post("/devices/999/on")
    assert resp.status_code == 502


def test_discover_lists_commissionable_devices(client: TestClient) -> None:
    resp = client.get("/devices/discover")
    assert resp.status_code == 200
    [dev] = resp.json()
    assert dev["source"] == "server"
    assert dev["long_discriminator"] == 3840
    assert dev["addresses"] == ["fd11:a1f0:d000::2"]
    assert dev["product_id"] is None  # 광고에 없던 필드는 None
    assert "rotating_id" not in dev  # 모르는 필드는 버린다


def test_discover_merges_both_scans(client: TestClient, lan: FakeLanScan) -> None:
    lan.devices = [{"source": "lan", "instance_name": "REAL01", "device_name": "현관등"}]
    resp = client.get("/devices/discover")
    assert resp.status_code == 200
    assert {d["instance_name"]: d["source"] for d in resp.json()} == {
        "ABCD1234": "server",
        "REAL01": "lan",
    }


def test_discover_dedupes_same_device_seen_by_both(
    client: TestClient, lan: FakeLanScan
) -> None:
    """호스트 네트워킹 환경에선 같은 기기가 양쪽에 잡힌다."""
    lan.devices = [{"source": "lan", "instance_name": "ABCD1234"}]
    [dev] = client.get("/devices/discover").json()
    assert dev["source"] == "server"


def test_discover_survives_one_scan_failing(
    client: TestClient, fake: FakeGateway, lan: FakeLanScan
) -> None:
    fake.fail = True
    lan.devices = [{"source": "lan", "instance_name": "REAL01"}]
    resp = client.get("/devices/discover")
    assert resp.status_code == 200
    assert [d["instance_name"] for d in resp.json()] == ["REAL01"]


def test_discover_502_only_when_both_scans_fail(
    client: TestClient, fake: FakeGateway, lan: FakeLanScan
) -> None:
    fake.fail = True
    lan.fail = True
    resp = client.get("/devices/discover")
    assert resp.status_code == 502
    assert "server" in resp.json()["detail"] and "lan" in resp.json()["detail"]
