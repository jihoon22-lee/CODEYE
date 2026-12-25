"""임시 설치의 전용 실행 파일과 직접 시작한 모의 서버만 회수한다."""
from contextlib import ExitStack, contextmanager
import os
from pathlib import Path
import signal
import subprocess
import sys
import time


def stop_child(child, timeout=10):
    """직접 시작한 Popen은 종료를 확인하고 반드시 회수한다."""
    child.terminate()
    try:
        child.wait(timeout=timeout)
    except subprocess.TimeoutExpired:
        child.kill()
        child.wait(timeout=timeout)


def matches(pid, binary):
    # 경로만 같거나 같은 inode를 다른 경로로 실행한 프로세스도 건드리지 않는다.
    exe = Path("/proc", str(pid), "exe")
    try:
        return exe.readlink() == binary and exe.samefile(binary)
    except (FileNotFoundError, ProcessLookupError, PermissionError):
        return False


def instances(binary):
    return [int(p.name) for p in Path("/proc").glob("[0-9]*") if matches(p.name, binary)]


def stop_leftovers(binary):
    """일반 stop 뒤 남은 전용 바이너리를 확인한다. PID 재사용 때 다른 프로세스에 신호를 보내지 않는다."""
    binary = binary.absolute()
    if not binary.is_file() or binary.is_symlink():
        return
    left = instances(binary)
    if not left:
        return
    for sig in (signal.SIGTERM, signal.SIGKILL):
        for pid in left:
            try:
                fd = os.pidfd_open(pid)
            except ProcessLookupError:
                continue
            try:
                if matches(pid, binary):
                    signal.pidfd_send_signal(fd, sig)
            except ProcessLookupError:
                pass
            finally:
                os.close(fd)
        deadline = time.monotonic() + 12
        while left and time.monotonic() < deadline:
            time.sleep(0.1)
            left = instances(binary)
        if not left:
            break
    if left:
        raise RuntimeError(f"시험 설치의 프로세스 {len(left)}개가 종료되지 않았습니다")
    if sys.exc_info()[0] is None:
        raise RuntimeError("시험 종료 뒤 남은 프로세스를 강제로 정리했습니다")


@contextmanager
def private_install(*binaries):
    """임시 디렉터리를 지우기 전에만 사용한다. 시험이 실패해도 DB를 닫기 전에 데몬을 회수한다."""
    with ExitStack() as cleanup:
        if sys.platform == "linux":
            for binary in binaries:
                cleanup.callback(stop_leftovers, binary)
        yield
