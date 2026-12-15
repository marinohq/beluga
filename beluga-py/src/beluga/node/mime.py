"""A file's media type from its name (spec/local-api.md "Media types"). An explicit table, so that a
file has the same type on every system (the platform tables differ). A test compares it with the
spec."""

from __future__ import annotations

from typing import Any, Final

from beluga.filex.filex import Media
from beluga.wire.bodies import valid_mime

_TYPES: Final[dict[str, str]] = {
    "jpg": "image/jpeg",
    "jpeg": "image/jpeg",
    "png": "image/png",
    "gif": "image/gif",
    "webp": "image/webp",
    "heic": "image/heic",
    "heif": "image/heif",
    "avif": "image/avif",
    "bmp": "image/bmp",
    "tif": "image/tiff",
    "tiff": "image/tiff",
    "svg": "image/svg+xml",
    "mp4": "video/mp4",
    "m4v": "video/mp4",
    "mov": "video/quicktime",
    "webm": "video/webm",
    "mkv": "video/x-matroska",
    "avi": "video/x-msvideo",
    "3gp": "video/3gpp",
    "mp3": "audio/mpeg",
    "m4a": "audio/mp4",
    "aac": "audio/aac",
    "ogg": "audio/ogg",
    "oga": "audio/ogg",
    "opus": "audio/ogg",
    "flac": "audio/flac",
    "wav": "audio/wav",
    "txt": "text/plain",
    "md": "text/markdown",
    "csv": "text/csv",
    "html": "text/html",
    "htm": "text/html",
    "json": "application/json",
    "xml": "application/xml",
    "pdf": "application/pdf",
    "rtf": "application/rtf",
    "epub": "application/epub+zip",
    "doc": "application/msword",
    "docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    "xls": "application/vnd.ms-excel",
    "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    "ppt": "application/vnd.ms-powerpoint",
    "pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
    "odt": "application/vnd.oasis.opendocument.text",
    "ods": "application/vnd.oasis.opendocument.spreadsheet",
    "odp": "application/vnd.oasis.opendocument.presentation",
    "zip": "application/zip",
    "gz": "application/gzip",
    "bz2": "application/x-bzip2",
    "xz": "application/x-xz",
    "tar": "application/x-tar",
    "7z": "application/x-7z-compressed",
    "rar": "application/vnd.rar",
    "apk": "application/vnd.android.package-archive",
}


def mime_of(name: str) -> str:
    """The type for the name's extension, "" when unknown."""
    i = name.rfind(".")
    if i <= 0 or not name[i:].isascii():  # Unicode case rules differ between languages
        return ""
    return _TYPES.get(name[i + 1 :].lower(), "")


KIND_NAMES: Final[tuple[str, ...]] = ("file", "image", "voice", "video")  # app-protocol §5.7


def kind_of(file: dict[str, Any]) -> str:
    """What a file item is: the kind it was sent or received as, else image or video by its media
    type, else file. Mirrors kindOf in beluga-go/node."""
    k = file.get("kind")
    if k in KIND_NAMES:
        return str(k)
    m = mime_of(file["name"])
    if m.startswith("image/"):
        return "image"
    if m.startswith("video/"):
        return "video"
    return "file"


def media_of(file: dict[str, Any]) -> Media:
    """What a 0.3.0 offer says about a file item (§5.7). No preview yet."""
    m = mime_of(file["name"])
    return Media(
        KIND_NAMES.index(kind_of(file)),
        m if valid_mime(m) else "",
        int(file.get("duration_ms", 0)),
    )


def media_for_name(name: str) -> Media:
    """What a shared folder's 0.3.0 offer says about a file of this name."""
    return media_of({"name": name})
