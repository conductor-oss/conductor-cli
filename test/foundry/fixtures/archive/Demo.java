/** Minimal long-running workload for the Foundry CLI integration demo. */
public final class Demo {
    public static void main(String[] args) throws InterruptedException {
        System.out.println("Hello from Foundry!");
        while (true) {
            Thread.sleep(60000);
        }
    }
}
