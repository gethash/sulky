-- The MCP tool an approval asks for ("server.tool"), where the harness
-- names it only in the tool call's input; detail then holds the arguments.
ALTER TABLE approval ADD COLUMN mcp TEXT;
