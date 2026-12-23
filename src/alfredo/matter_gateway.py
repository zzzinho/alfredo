"""python-matter-server WebSocket 어댑터.

무거운 chip 파이썬 바인딩에 의존하지 않고, 문서화된 raw WS JSON 프로토콜만
사용하는 얇은 request/response 레이어다. message_id 로 요청-응답을 상관시키고,
구독 이벤트 메시지는 (MVP에선) 무시한다.

프로토콜 요약:
  요청   : {"message_id": "<id>", "command": "<cmd>", "args": {...}}
  성공   : {"message_id": "<id>", "result": <any>}
  에러   : {"message_id": "<id>", "error_code": <int>, "details": "<str>"}
  서버정보: 접속 직후 1회 (message_id 없음, "fabric_id" 포함)
  이벤트 : message_id 없는 구독/노드 변경 알림 → 무시
"""

from __future__ import annotations

import asyncio
import logging
from itertools import count
from typing import Any

import aiohttp

logger = logging.getLogger(__name__)

# OnOff 클러스터(데이터 모델 상수)
ONOFF_CLUSTER_ID = 6
ONOFF_ATTRIBUTE_ID = 0
DEFAULT_ENDPOINT_ID = 1
# read_attribute 경로: "<endpoint>/<cluster>/<attribute>"
ONOFF_ATTR_PATH = f"{DEFAULT_ENDPOINT_ID}/{ONOFF_CLUSTER_ID}/{ONOFF_ATTRIBUTE_ID}"


class MatterError(RuntimeError):
    """matter-server가 반환한 에러 또는 게이트웨이 통신 오류."""

    def __init__(self, message: str, *, error_code: int | None = None) -> None:
        super().__init__(message)
        self.error_code = error_code


class MatterGateway:
    """matter-server WS 연결 1개를 유지하며 명령을 중계한다."""

    def __init__(
        self,
        ws_url: str,
        *,
        command_timeout: float = 30.0,
        commission_timeout: float = 120.0,
    ) -> None:
        self._ws_url = ws_url
        self._command_timeout = command_timeout
        self._commission_timeout = commission_timeout

        self._session: aiohttp.ClientSession | None = None
        self._ws: aiohttp.ClientWebSocketResponse | None = None
        self._reader_task: asyncio.Task[None] | None = None
        self._ids = count(1)
        self._pending: dict[str, asyncio.Future[dict[str, Any]]] = {}
        self._lock = asyncio.Lock()
        self.server_info: dict[str, Any] | None = None

    # --- 연결 수명 주기 ---------------------------------------------------

    async def connect(self) -> None:
        """WS 연결을 열고 서버 정보 메시지를 수신한 뒤 리더를 시작한다."""
        async with self._lock:
            if self._ws is not None and not self._ws.closed:
                return
            self._session = aiohttp.ClientSession()
            self._ws = await self._session.ws_connect(self._ws_url, heartbeat=30)
            # 접속 직후 서버 정보 메시지 1개 수신
            first = await self._ws.receive_json()
            if "fabric_id" in first:
                self.server_info = first
                logger.info(
                    "matter-server 연결됨: sdk=%s fabric=%s",
                    first.get("sdk_version"),
                    first.get("fabric_id"),
                )
            self._reader_task = asyncio.create_task(self._reader())

    async def close(self) -> None:
        async with self._lock:
            if self._reader_task:
                self._reader_task.cancel()
                self._reader_task = None
            if self._ws and not self._ws.closed:
                await self._ws.close()
            if self._session and not self._session.closed:
                await self._session.close()
            self._ws = None
            self._session = None
            for fut in self._pending.values():
                if not fut.done():
                    fut.set_exception(MatterError("연결이 종료되었습니다"))
            self._pending.clear()

    async def _reader(self) -> None:
        """수신 메시지를 message_id로 상관시켜 pending future를 해소한다."""
        assert self._ws is not None
        try:
            async for msg in self._ws:
                if msg.type != aiohttp.WSMsgType.TEXT:
                    continue
                data = msg.json()
                msg_id = data.get("message_id")
                fut = self._pending.pop(msg_id, None) if msg_id else None
                if fut is not None:
                    if not fut.done():
                        fut.set_result(data)
                else:
                    # 서버 정보(재수신) 또는 구독 이벤트 → MVP에선 무시
                    logger.debug("unsolicited message: %s", data.get("event") or "info")
        except asyncio.CancelledError:
            raise
        except Exception as exc:  # 연결 끊김 등
            logger.warning("WS reader 종료: %s", exc)
            for fut in self._pending.values():
                if not fut.done():
                    fut.set_exception(MatterError(f"연결이 끊겼습니다: {exc}"))
            self._pending.clear()

    # --- 저수준 명령 -----------------------------------------------------

    async def _send_command(
        self, command: str, args: dict[str, Any] | None = None, *, timeout: float | None = None
    ) -> Any:
        if self._ws is None or self._ws.closed:
            await self.connect()
        assert self._ws is not None

        message_id = str(next(self._ids))
        loop = asyncio.get_running_loop()
        fut: asyncio.Future[dict[str, Any]] = loop.create_future()
        self._pending[message_id] = fut

        await self._ws.send_json(
            {"message_id": message_id, "command": command, "args": args or {}}
        )
        try:
            data = await asyncio.wait_for(fut, timeout or self._command_timeout)
        except asyncio.TimeoutError as exc:
            self._pending.pop(message_id, None)
            raise MatterError(f"'{command}' 응답 타임아웃") from exc

        if "error_code" in data:
            raise MatterError(
                data.get("details") or f"'{command}' 실패",
                error_code=data.get("error_code"),
            )
        return data.get("result")

    # --- 고수준 API ------------------------------------------------------

    async def commission(self, code: str) -> int:
        """QR/수동 페어링 코드로 기기를 커미셔닝하고 node_id를 반환한다."""
        result = await self._send_command(
            "commission_with_code",
            {"code": code, "network_only": True},
            timeout=self._commission_timeout,
        )
        node_id = _extract_node_id(result)
        if node_id is None:
            raise MatterError("커미셔닝 응답에서 node_id를 찾지 못했습니다")
        return node_id

    async def discover(self) -> list[dict[str, Any]]:
        """같은 네트워크에서 커미셔닝 대기 중인 기기를 mDNS로 탐색한다.

        matter-server의 'discover'는 _matterc._udp(커미셔닝 모드) 광고만 본다.
        이미 커미셔닝된 노드는 여기 안 나오고 list_nodes()로 조회한다.
        CHIP SDK가 내부적으로 ~5초 스캔 후 응답하므로 기본 타임아웃으로 충분하다.
        """
        result = await self._send_command("discover")
        return [d for d in (result or []) if isinstance(d, dict)]

    async def list_nodes(self) -> list[dict[str, Any]]:
        """커미셔닝된 노드 목록(요약)을 반환한다."""
        result = await self._send_command("get_nodes")
        nodes = result or []
        return [
            {
                "node_id": node.get("node_id"),
                "available": node.get("available", False),
            }
            for node in nodes
            if isinstance(node, dict)
        ]

    async def turn_on(self, node_id: int) -> None:
        await self._onoff_command(node_id, "On")

    async def turn_off(self, node_id: int) -> None:
        await self._onoff_command(node_id, "Off")

    async def _onoff_command(self, node_id: int, command_name: str) -> None:
        await self._send_command(
            "device_command",
            {
                "node_id": node_id,
                "endpoint_id": DEFAULT_ENDPOINT_ID,
                "cluster_id": ONOFF_CLUSTER_ID,
                "command_name": command_name,
                "payload": {},
            },
        )

    async def get_state(self, node_id: int) -> bool:
        """OnOff 속성(1/6/0)을 읽어 on/off 상태를 반환한다."""
        result = await self._send_command(
            "read_attribute",
            {"node_id": node_id, "attribute_path": ONOFF_ATTR_PATH},
        )
        return _extract_bool(result, ONOFF_ATTR_PATH)


def _extract_node_id(result: Any) -> int | None:
    """commission 응답(노드 dict 또는 node_id)에서 node_id 추출."""
    if isinstance(result, int):
        return result
    if isinstance(result, dict):
        nid = result.get("node_id")
        return int(nid) if nid is not None else None
    return None


def _extract_bool(result: Any, path: str) -> bool:
    """read_attribute 응답에서 bool 값 추출(값 직접 또는 path→값 dict 모두 대응)."""
    if isinstance(result, dict):
        if path in result:
            return bool(result[path])
        if len(result) == 1:
            return bool(next(iter(result.values())))
    return bool(result)
