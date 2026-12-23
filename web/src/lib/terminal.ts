const CSI_PATTERN = /\u001b\[[0-?]*[ -/]*[@-~]/g;
const OSC_PATTERN = /\u001b\][^\u0007]*(?:\u0007|\u001b\\)/g;
const SIMPLE_ESCAPE_PATTERN = /\u001b[@-Z\\-_]/g;

export function stripAnsi(input: string): string {
  return input
    .replace(OSC_PATTERN, "")
    .replace(CSI_PATTERN, "")
    .replace(SIMPLE_ESCAPE_PATTERN, "");
}

export function normalizeTerminalText(input: string): string {
  return stripAnsi(input).replace(/\r\n/g, "\n").replace(/\r/g, "\n");
}
