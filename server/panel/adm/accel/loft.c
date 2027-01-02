// Accel-PPP IPDB module, built against the same source tree as accel-pppd.
// Only the daemon sees PPP and AF_PACKET. Loft receives authenticated,
// packet-delimited IPv4 over the local Unix socket, never a privileged fd.
#include <arpa/inet.h>
#include <errno.h>
#include <linux/if_packet.h>
#include <linux/if_ether.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>
#include "triton.h"
#include "ipdb.h"
#include "events.h"
#include "log.h"

struct link {
    struct ipv4db_item_t ip;
    struct ap_session *ses;
    struct triton_md_handler_t node, ppp;
    struct sockaddr_ll addr;
};

static struct ipdb_t db;

static int from_ppp(struct triton_md_handler_t *h)
{
    struct link *l = container_of(h, struct link, ppp);
    unsigned char b[2048];
    ssize_t n;
    while ((n = recv(h->fd, b, sizeof(b), MSG_DONTWAIT | MSG_TRUNC)) > 0) {
        if (n < 20 || n > sizeof(b) || (b[0] >> 4) != 4 ||
            memcmp(b + 12, &l->ip.peer_addr, 4))
            continue;
        send(l->node.fd, b, n, MSG_NOSIGNAL | MSG_DONTWAIT);
    }
    return 0;
}

static int from_node(struct triton_md_handler_t *h)
{
    struct link *l = container_of(h, struct link, node);
    unsigned char b[2048];
    for (;;) {
        ssize_t n = recv(h->fd, b, sizeof(b), MSG_DONTWAIT | MSG_TRUNC);
        if (n < 0 && errno == EINTR) continue;
        if (n < 0 && errno == EAGAIN) return 0;
        if (n <= 0) {
            triton_md_disable_handler(h, MD_MODE_READ);
            ap_session_terminate(l->ses, TERM_ADMIN_RESET, 1);
            return 1;
        }
        if (n < 20 || n > sizeof(b) || (b[0] >> 4) != 4 ||
            memcmp(b + 16, &l->ip.peer_addr, 4))
            continue;
        sendto(l->ppp.fd, b, n, MSG_DONTWAIT, (struct sockaddr *)&l->addr, sizeof(l->addr));
    }
}

static void release(struct ap_session *ses, struct ipv4db_item_t *ip)
{
    struct link *l = container_of(ip, struct link, ip);
    triton_md_unregister_handler(&l->node, 1);
    triton_md_unregister_handler(&l->ppp, 1);
    free(l);
}

static struct ipv4db_item_t *lease(struct ap_session *ses)
{
    const char *path = conf_get_opt("loft", "socket");
    struct sockaddr_un sa = { .sun_family = AF_UNIX };
    struct timeval deadline = { .tv_sec = 3 };
    unsigned char reply[8];
    int one = 1;
    if (!path || strlen(path) >= sizeof(sa.sun_path) || !ses->username ||
        ses->ctrl->type != CTRL_TYPE_SSTP || ses->ifindex <= 0) return NULL;
    struct link *l = calloc(1, sizeof(*l));
    if (!l) return NULL;
    l->ip.owner = &db;
    l->ses = ses;
    l->node.fd = socket(AF_UNIX, SOCK_SEQPACKET | SOCK_CLOEXEC, 0);
    l->ppp.fd = socket(AF_PACKET, SOCK_DGRAM | SOCK_CLOEXEC | SOCK_NONBLOCK, 0);
    if (l->node.fd < 0 || l->ppp.fd < 0) goto fail;
    l->addr.sll_family = AF_PACKET;
    l->addr.sll_protocol = htons(ETH_P_IP);
    l->addr.sll_ifindex = ses->ifindex;
    setsockopt(l->ppp.fd, SOL_PACKET, PACKET_IGNORE_OUTGOING, &one, sizeof(one));
    if (bind(l->ppp.fd, (struct sockaddr *)&l->addr, sizeof(l->addr))) goto fail;
    strcpy(sa.sun_path, path);
    if (setsockopt(l->node.fd, SOL_SOCKET, SO_RCVTIMEO, &deadline, sizeof(deadline)) ||
        setsockopt(l->node.fd, SOL_SOCKET, SO_SNDTIMEO, &deadline, sizeof(deadline)) ||
        connect(l->node.fd, (struct sockaddr *)&sa, sizeof(sa))) goto fail;
    size_t n = strlen(ses->username);
    if (n == 0 || n > 96 ||
        send(l->node.fd, ses->username, n, MSG_NOSIGNAL) != n ||
        recv(l->node.fd, reply, sizeof(reply), MSG_TRUNC) != sizeof(reply)) goto fail;
    memcpy(&l->ip.peer_addr, reply, 4);
    memcpy(&l->ip.addr, reply + 4, 4);
    l->node.read = from_node;
    l->ppp.read = from_ppp;
    triton_md_register_handler(ses->ctrl->ctx, &l->node);
    triton_md_register_handler(ses->ctrl->ctx, &l->ppp);
    if (triton_md_enable_handler(&l->node, MD_MODE_READ) ||
        triton_md_enable_handler(&l->ppp, MD_MODE_READ)) {
        release(ses, &l->ip);
        return NULL;
    }
    // A client asking for both DNS options may drop both on a NAK/REJ
    // of only the secondary. Keep resolution on this segment's gateway.
    struct ev_dns_t dns = { .ses = ses, .dns1 = l->ip.addr, .dns2 = l->ip.addr };
    triton_event_fire(EV_DNS, &dns);
    return &l->ip;
fail:
    log_ppp_warn("loft: could not obtain a device lease (interface %d)\n", ses->ifindex);
    if (l->node.fd >= 0) close(l->node.fd);
    if (l->ppp.fd >= 0) close(l->ppp.fd);
    free(l);
    return NULL;
}

static void init(void)
{
    db.get_ipv4 = lease;
    db.put_ipv4 = release;
    ipdb_register(&db);
}
DEFINE_INIT(50, init);
