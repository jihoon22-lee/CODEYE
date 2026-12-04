// Builds the core of the Linux engine with stand-ins for the kernel datapath and the relay, teaches the
// DNS table one name through a hosts file, and reports the destination text the connection log gets for an
// address with a known name and for one without.
#include "../Linux/src/ProxyBridge.c"

int pb_relay_start(const struct pb_relay_cfg *cfg) { (void)cfg; return 0; }
void pb_relay_stop(void) {}
uint16_t pb_relay_tcp_port(void) { return 0; }
uint16_t pb_relay_udp_port(void) { return 0; }
int pb_relay_test_proxy(const struct pb_proxy *proxy, const char *h, uint16_t p, char *buf, size_t n) { (void)proxy; (void)h; (void)p; (void)buf; (void)n; return -1; }
int pb_relay_flows(struct pb_flow_info *out, int max) { (void)out; (void)max; return 0; }
int pb_relay_check_proxy(const struct pb_proxy *proxy, const char *h, uint16_t p, pb_check_cb cb, void *user) { (void)proxy; (void)h; (void)p; (void)cb; (void)user; return -1; }
int pb_bpf_start(const struct pb_bpf_cfg *cfg, pb_event_cb cb) { (void)cfg; (void)cb; return -1; }
void pb_bpf_detach(void) {}
void pb_bpf_stop(void) {}
void pb_bpf_set_flags(bool log, bool dns_via_proxy) { (void)log; (void)dns_via_proxy; }
void pb_bpf_set_paused(bool paused) { (void)paused; }
int pb_bpf_sync(const struct pb_rule_view *v, size_t n) { (void)v; (void)n; return 0; }
void pb_bpf_learn(const struct pb_orig *o, const char *exe, const struct pb_rule_view *v, size_t n) { (void)o; (void)exe; (void)v; (void)n; }
void pb_bpf_set_exempt(const uint32_t *t, size_t n) { (void)t; (void)n; }
bool pb_bpf_exe_path(uint32_t dev, uint64_t ino, char *out, size_t n) { (void)dev; (void)ino; (void)out; (void)n; return false; }
void pb_bpf_dom_set(uint32_t r, uint32_t ip) { (void)r; (void)ip; }
void pb_bpf_dom_clear(void) {}
int pb_bpf_take_tcp_orig(uint32_t ip, uint16_t port, struct pb_orig *out) { (void)ip; (void)port; (void)out; return -1; }
int pb_bpf_get_udp_flow(uint32_t ip, struct pb_orig *out) { (void)ip; (void)out; return -1; }

static char last_dest[1024];

static void on_conn(const char *name, uint32_t pid, const char *dest, uint16_t port, const char *info)
{
    (void)name; (void)pid; (void)port; (void)info;
    snprintf(last_dest, sizeof last_dest, "%s", dest);
}

static const char *log_for(uint8_t a, uint8_t b, uint8_t c, uint8_t d, uint16_t port)
{
    uint8_t addr[16] = {0};
    addr[10] = 0xff; addr[11] = 0xff;
    addr[12] = a; addr[13] = b; addr[14] = c; addr[15] = d;
    last_dest[0] = 0;
    emit_connection(4242, "client", AF_INET, addr, port, IPPROTO_TCP, PB_ACT_DIRECT, 0);
    return last_dest;
}

int main(void)
{
    const char *tmp = getenv("TMPDIR");
    char hosts[512];
    snprintf(hosts, sizeof hosts, "%s/pd_hosts", tmp && *tmp ? tmp : "/tmp");
    FILE *f = fopen(hosts, "w");
    if (!f) { printf("SETUP PROBLEM: cannot write %s\n", hosts); return 2; }
    fprintf(f, "10.9.9.9 known.example\n");
    fclose(f);
    struct pb_dns_result res;
    if (pb_dns_load_hosts(hosts, &res) <= 0) { printf("SETUP PROBLEM: hosts file not loaded\n"); return 2; }

    atomic_store(&G.traffic_logging, true);
    atomic_store(&G.log_every, true);
    G.conn_cb = on_conn;

    int bad = 0;
    const char *known = log_for(10, 9, 9, 9, 443);
    printf("known address logged as: %s\n", known);
    if (!strstr(known, "(known.example)")) { printf("SETUP PROBLEM: the known name was not shown\n"); return 2; }

    const char *unknown = log_for(10, 1, 2, 3, 8443);
    printf("unknown address logged as: ");
    for (const char *p = unknown; *p; p++) putchar((unsigned char)*p >= 0x20 && (unsigned char)*p < 0x7f ? *p : '?');
    putchar('\n');
    if (strcmp(unknown, "10.1.2.3") != 0) {
        printf("NAME TEXT FOR UNKNOWN ADDRESS: the log shows a name the DNS table never returned\n");
        bad = 1;
    }
    remove(hosts);
    return bad;
}
