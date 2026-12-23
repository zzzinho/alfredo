"""FastAPI 앱 진입점.

lifespan에서 MatterGateway WS 연결을 1개 열어 앱 전역에서 재사용하고,
종료 시 정리한다. 라우터의 get_gateway 의존성을 이 인스턴스로 오버라이드한다.
"""

from __future__ import annotations

import logging
from contextlib import asynccontextmanager
from typing import AsyncIterator

from fastapi import FastAPI

from .config import get_settings
from .matter_gateway import MatterGateway
from .routers import devices

logging.basicConfig(level=logging.INFO)


@asynccontextmanager
async def lifespan(app: FastAPI) -> AsyncIterator[None]:
    settings = get_settings()
    gateway = MatterGateway(
        settings.matter_ws_url,
        command_timeout=settings.command_timeout,
        commission_timeout=settings.commission_timeout,
    )
    await gateway.connect()
    app.dependency_overrides[devices.get_gateway] = lambda: gateway
    app.state.gateway = gateway
    try:
        yield
    finally:
        await gateway.close()


app = FastAPI(title="Alfredo", version="0.1.0", lifespan=lifespan)
app.include_router(devices.router)


@app.get("/health", tags=["meta"])
async def health() -> dict[str, object]:
    gateway: MatterGateway = app.state.gateway
    return {"status": "ok", "matter_server": gateway.server_info}
