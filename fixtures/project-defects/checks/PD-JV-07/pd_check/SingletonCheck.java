import com.ulisesbocchio.jasyptspringboot.util.Singleton;

import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicInteger;

// Starts several threads that ask a lazily built value for its instance at the same moment, with a
// slow supplier, and counts how many times the supplier ran and how many distinct instances came back.
public class SingletonCheck {
    public static void main(String[] args) throws Exception {
        int rounds = 5;
        int threads = 8;
        int worstCalls = 0;
        int worstInstances = 0;
        for (int round = 0; round < rounds; round++) {
            AtomicInteger calls = new AtomicInteger();
            Singleton<Object> lazy = Singleton.from(() -> {
                calls.incrementAndGet();
                try {
                    Thread.sleep(200);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                }
                return new Object();
            });
            CountDownLatch start = new CountDownLatch(1);
            List<Object> seen = java.util.Collections.synchronizedList(new ArrayList<>());
            List<Thread> workers = new ArrayList<>();
            for (int i = 0; i < threads; i++) {
                Thread t = new Thread(() -> {
                    try {
                        start.await();
                    } catch (InterruptedException e) {
                        return;
                    }
                    seen.add(lazy.get());
                });
                t.start();
                workers.add(t);
            }
            start.countDown();
            for (Thread t : workers) {
                t.join();
            }
            long distinct = seen.stream().map(System::identityHashCode).distinct().count();
            worstCalls = Math.max(worstCalls, calls.get());
            worstInstances = Math.max(worstInstances, (int) distinct);
        }
        System.out.println("most supplier runs in one round: " + worstCalls + ", most distinct instances: " + worstInstances);
        if (worstCalls != 1 || worstInstances != 1) {
            System.out.println("SUPPLIER RAN MORE THAN ONCE: concurrent first calls built separate instances");
            System.exit(1);
        }
        System.out.println("ok: one supplier run and one instance in every round");
    }
}
