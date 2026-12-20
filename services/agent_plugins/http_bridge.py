"""An MCP server over HTTP, offered again over stdio.

The gateway reaches the agent's plugins as child processes. A server on the
LAN (Home Assistant's /api/mcp) cannot be reached from the gateway itself:
macOS refuses the launchd-started Go binary the local network ("no route to
host" while curl from a shell answers), and allows this Python. So the
gateway starts this bridge, which connects to the server and passes the tool
list and every call through unchanged.

    http_bridge.py URL TOKEN_FILE

TOKEN_FILE holds the bearer token (mode 0600); it is read here and never
printed.
"""
import asyncio
import sys

import mcp.types as types
from mcp.client.session import ClientSession
from mcp.client.streamable_http import streamablehttp_client
from mcp.server.lowlevel import Server
from mcp.server.stdio import stdio_server


async def main(url: str, token_file: str) -> None:
    with open(token_file, encoding="utf-8") as f:
        token = f.read().strip()
    headers = {"Authorization": f"Bearer {token}"}
    async with streamablehttp_client(url, headers=headers) as (read, write, _):
        async with ClientSession(read, write) as upstream:
            await upstream.initialize()
            server = Server("http-bridge")

            @server.list_tools()
            async def list_tools() -> list[types.Tool]:
                return (await upstream.list_tools()).tools

            @server.call_tool(validate_input=False)
            async def call_tool(name: str, arguments: dict) -> types.CallToolResult:
                return await upstream.call_tool(name, arguments)

            async with stdio_server() as (r, w):
                await server.run(r, w, server.create_initialization_options())


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit("usage: http_bridge.py URL TOKEN_FILE")
    asyncio.run(main(sys.argv[1], sys.argv[2]))
