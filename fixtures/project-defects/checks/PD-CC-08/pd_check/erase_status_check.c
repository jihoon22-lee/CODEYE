// Runs the payload update against a stand-in host command channel whose erase command fails,
// and reports whether the status handed back is one of the small payload_update_err codes that
// callers switch on, and not one that names a different stage.
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "protocol/payload_update.h"
#include "protocol/payload_info.h"
#include "protocol/host_cmd.h"

static int erase_status;

// Stand-in for the device channel: erase requests fail with the configured status,
// everything else succeeds.
int libhoth_hostcmd_exec(struct libhoth_device* dev, uint16_t command, uint8_t version,
                         const void* req_payload, size_t req_payload_size, void* resp_buf,
                         size_t resp_buf_size, size_t* out_resp_size) {
  (void)dev; (void)command; (void)version; (void)resp_buf; (void)resp_buf_size;
  if (out_resp_size) *out_resp_size = 0;
  if (req_payload && req_payload_size >= sizeof(struct payload_update_packet)) {
    struct payload_update_packet p;
    memcpy(&p, req_payload, sizeof(p));
    if (p.type == PAYLOAD_UPDATE_ERASE) return erase_status;
  }
  return 0;
}

static uint8_t image[64 * 1024];

static int run(size_t size, int status, const char* what) {
  memset(image, 0xFF, sizeof(image));
  int64_t magic = TITAN_IMAGE_DESCRIPTOR_MAGIC;
  memset(image, 0, 256);
  memcpy(image, &magic, sizeof(magic));
  erase_status = status;
  int r = (int)libhoth_payload_update(NULL, image, size, false);
  bool small = r > PAYLOAD_UPDATE_OK && r < 64;
  bool other_stage = r == PAYLOAD_UPDATE_BAD_IMG || r == PAYLOAD_UPDATE_INITIATE_FAIL ||
                     r == PAYLOAD_UPDATE_FLASH_FAIL || r == PAYLOAD_UPDATE_FINALIZE_FAIL ||
                     r == PAYLOAD_UPDATE_READ_FAIL || r == PAYLOAD_UPDATE_IMAGE_NOT_SECTOR_ALIGNED;
  if (!small || other_stage) {
    printf("STATUS OUT OF CONTRACT: %s erase failing with %d returned %d\n", what, status, r);
    return 1;
  }
  printf("ok: %s erase failing with %d returned code %d\n", what, status, r);
  return 0;
}

int main(void) {
  int bad = 0;
  bad |= run(64 * 1024, -1, "block");
  bad |= run(4 * 1024, -1, "sector");
  bad |= run(4 * 1024, HTOOL_ERROR_HOST_COMMAND_START + 2, "sector");
  return bad;
}
