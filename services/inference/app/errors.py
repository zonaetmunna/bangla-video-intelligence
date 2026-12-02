"""Errors as RFC 9457 problem details (application/problem+json) with a stable ``code``."""

from __future__ import annotations

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from starlette.exceptions import HTTPException as StarletteHTTPException

PROBLEM_JSON = "application/problem+json"


class ServiceError(Exception):
    """Base error. Subclasses set the HTTP status, title and stable code."""

    status = 500
    code = "internal"
    title = "Internal error"

    def __init__(self, detail: str = "") -> None:
        super().__init__(detail or self.title)
        self.detail = detail


class InvalidInput(ServiceError):
    status, code, title = 400, "invalid_input", "Invalid input"


class PayloadTooLarge(ServiceError):
    status, code, title = 413, "payload_too_large", "Payload too large"


class UnsupportedMedia(ServiceError):
    status, code, title = 415, "unsupported_media", "Unsupported media"


class NotImplementedYet(ServiceError):
    status, code, title = 501, "not_implemented", "Not implemented"


class ModelUnavailable(ServiceError):
    status, code, title = 503, "model_unavailable", "Model unavailable"


class UpstreamError(ServiceError):
    status, code, title = 503, "upstream_error", "Could not fetch the audio"


def problem_response(status: int, title: str, code: str, detail: str = "") -> JSONResponse:
    body: dict[str, object] = {
        "type": "about:blank",
        "title": title,
        "status": status,
        "code": code,
    }
    if detail:
        body["detail"] = detail
    return JSONResponse(body, status_code=status, media_type=PROBLEM_JSON)


def _http_code(status: int) -> str:
    return {404: "not_found", 405: "method_not_allowed"}.get(status, "http_error")


def install_error_handlers(app: FastAPI) -> None:
    @app.exception_handler(ServiceError)
    async def _service_error(_: Request, exc: ServiceError) -> JSONResponse:
        return problem_response(exc.status, exc.title, exc.code, exc.detail)

    @app.exception_handler(RequestValidationError)
    async def _validation_error(_: Request, exc: RequestValidationError) -> JSONResponse:
        parts = []
        for err in exc.errors():
            loc = ".".join(str(p) for p in err.get("loc", ()) if p != "body")
            parts.append(f"{loc}: {err.get('msg', 'invalid')}" if loc else err.get("msg", ""))
        return problem_response(400, "Invalid input", "invalid_input", "; ".join(parts))

    @app.exception_handler(StarletteHTTPException)
    async def _http_error(_: Request, exc: StarletteHTTPException) -> JSONResponse:
        return problem_response(exc.status_code, str(exc.detail), _http_code(exc.status_code))
