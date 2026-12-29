"""같은 계정의 검증 프로그램에서 실제 모델에 배정할 자리를 나눠 쓴다."""

import argparse
from contextlib import contextmanager, ExitStack
import errno
import os
from pathlib import Path
import time

if os.name == "nt":
    import msvcrt
else:
    import fcntl


CAPACITY = 4


def _lock(handle):
    try:
        if os.name == "nt":
            handle.seek(0)
            msvcrt.locking(handle.fileno(), msvcrt.LK_NBLCK, 1)
        else:
            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError as error:
        if error.errno in (errno.EACCES, errno.EAGAIN):
            return False
        raise
    return True


@contextmanager
def reserve(count=1, *, timeout=None):
    """Reserve the upper bound for a whole evaluation, including its shutdown."""
    if type(count) is not int or not 1 <= count <= CAPACITY:
        raise ValueError(f"실제 모델의 동시 실행 수는 1~{CAPACITY}개입니다.")
    # The caller's home is shared across checkouts and temporary databases.
    # Never unlink lock files while other processes can hold them open.
    root = Path.home() / ".cache" / "codeye" / "evaluation"
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    deadline = None if timeout is None else time.monotonic() + timeout
    while True:
        with ExitStack() as stack:
            seats = []
            for number in range(CAPACITY):
                handle = stack.enter_context((root / f"model-{number}.lock").open("a+b"))
                if _lock(handle):
                    seats.append(handle)
                    if len(seats) == count:
                        yield tuple(seats)
                        return
        # Never retain a subset while waiting for other evaluations to end.
        if deadline is not None and time.monotonic() >= deadline:
            raise TimeoutError("실제 모델의 빈자리를 기다리는 시간이 끝났습니다.")
        time.sleep(0.1)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--slots", type=int, required=True, choices=range(1, CAPACITY + 1),
                        help="검증 명령이 동시에 사용할 모델 호출 수의 상한")
    parser.add_argument("command", nargs=argparse.REMAINDER, help="검증이 끝날 때까지 실행할 명령과 인자")
    args = parser.parse_args()
    command = args.command
    if command[:1] == ["--"]:
        command = command[1:]
    if not command:
        parser.error("검증 명령을 지정하세요.")
    with reserve(args.slots) as seats:
        # Transfer the locks to the command. No shell, supervisor or PID file.
        for seat in seats:
            os.set_inheritable(seat.fileno(), True)
        os.execvp(command[0], command)


if __name__ == "__main__":
    main()
