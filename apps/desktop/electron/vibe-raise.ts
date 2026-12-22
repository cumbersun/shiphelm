import { execFile } from 'node:child_process';

/**
 * Bring the terminal/IDE that owns a Vibe session to the foreground (macOS only).
 * We walk up the process tree from the session's pid and activate the first GUI
 * ancestor via AppleScript. Best-effort; failures are swallowed.
 *
 * NOTE: pid resolution by session is approximate — the gateway records os.Getppid()
 * of the hook process, which is the Claude Code CLI; its terminal is an ancestor.
 */
export function raiseSourceByPid(pid: number | null): void {
	if (process.platform !== 'darwin' || !pid || pid <= 0) return;
	const script = `
on run argv
  set theTarget to (item 1 of argv) as integer
  tell application "System Events"
    set procs to every process whose unix id is theTarget
    if (count of procs) > 0 then
      set frontmost of (item 1 of procs) to true
    end if
  end tell
end run`;
	execFile('osascript', ['-e', script, String(pid)], () => {
		/* best-effort */
	});
}
