
// Check module appended to the receive module of the work copy. It plays the receiving side: a second thread marks
// the waited-for range as downloaded and wakes waiters, the way received data is recorded, while the controller
// blocks for that range. A blocking fetch must return as soon as the range is recorded; a wait that runs into the
// download timeout although the range was recorded fails the check.
#[cfg(test)]
mod pd_fetch_wait_check {
    use std::sync::atomic::{AtomicBool, AtomicUsize};
    use std::sync::{Arc, Barrier, Condvar, Mutex};
    use std::thread;
    use std::time::Duration;

    use tokio::sync::Semaphore;

    use super::super::{
        AudioFetchParams, AudioFileDownloadStatus, AudioFileShared, StreamLoaderController,
    };
    use crate::range_set::{Range, RangeSet};

    fn shared(file_size: usize) -> Arc<AudioFileShared> {
        Arc::new(AudioFileShared {
            cdn_url: String::new(),
            file_size,
            bytes_per_second: 0,
            cond: Condvar::new(),
            download_status: Mutex::new(AudioFileDownloadStatus {
                requested: RangeSet::new(),
                downloaded: RangeSet::new(),
            }),
            download_streaming: AtomicBool::new(false),
            download_slots: Semaphore::new(1),
            ping_time_ms: AtomicUsize::new(0),
            read_position: AtomicUsize::new(0),
            throughput: AtomicUsize::new(0),
        })
    }

    #[test]
    fn blocking_fetch_sees_data_recorded_while_it_starts_waiting() {
        let _ = AudioFetchParams::set(AudioFetchParams {
            download_timeout: Duration::from_millis(250),
            ..AudioFetchParams::default()
        });
        let rounds = 2000usize;
        let mut timeouts = 0usize;
        for round in 0..rounds {
            let file_size = 4096;
            let shared = shared(file_size);
            let controller = StreamLoaderController {
                channel_tx: None,
                stream_shared: Some(Arc::clone(&shared)),
                file_size,
            };
            let barrier = Arc::new(Barrier::new(2));
            let (writer_shared, writer_barrier) = (Arc::clone(&shared), Arc::clone(&barrier));
            // Record the data at the first moment the status is free after the controller has held it once (or
            // after a bounded spin, so that a round never hangs); vary the start a little between rounds.
            let delay = round % 50;
            let writer = thread::spawn(move || {
                writer_barrier.wait();
                for _ in 0..delay {
                    std::hint::spin_loop();
                }
                let mut seen_held = false;
                let mut spins = 0u64;
                let mut status = loop {
                    match writer_shared.download_status.try_lock() {
                        Ok(guard) if seen_held || spins > 2_000_000 => break guard,
                        Ok(guard) => drop(guard),
                        Err(_) => seen_held = true,
                    }
                    spins += 1;
                    std::hint::spin_loop();
                };
                status.downloaded.add_range(&Range::new(0, 1024));
                writer_shared.cond.notify_all();
            });
            barrier.wait();
            let result = controller.fetch_blocking(Range::new(0, 1024));
            writer.join().unwrap();
            if result.is_err() {
                timeouts += 1;
                if timeouts >= 5 {
                    break;
                }
            }
        }
        println!("{rounds} blocking fetches, {timeouts} ended in the download timeout");
        if timeouts > 0 {
            panic!(
                "WAITER MISSED THE DATA: {timeouts} of {rounds} blocking fetches timed out after the range was recorded"
            );
        }
    }
}
