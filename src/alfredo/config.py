"""환경 변수 기반 설정 (ALFREDO_ 접두사)."""

from __future__ import annotations

from functools import lru_cache

from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_prefix="ALFREDO_",
        env_file=".env",
        env_file_encoding="utf-8",
        extra="ignore",
    )

    # python-matter-server WebSocket 주소
    matter_ws_url: str = "ws://localhost:5580/ws"

    # 일반 명령 응답 대기(초)
    command_timeout: float = 30.0
    # 커미셔닝은 오래 걸리므로 별도(초)
    commission_timeout: float = 120.0


@lru_cache
def get_settings() -> Settings:
    return Settings()
