"use strict";

async function sendJson(url, payload) {
  const response = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return { ok: response.ok, body: await response.json() };
}

function setUpBookingForm(form) {
  const itemUrl = `/api/items/${form.dataset.item}`;
  const start = form.elements.start_date;
  const end = form.elements.end_date;
  const freeUnits = document.getElementById("free-units");
  const messageBox = document.getElementById("form-message");
  const bookingButton = form.querySelector("button[type=submit]");
  const waitlistButton = document.getElementById("waitlist-button");
  let lastLookup = 0;

  function showMessage(text) {
    messageBox.textContent = text;
    messageBox.hidden = false;
  }

  async function showFreeUnits() {
    const lookup = ++lastLookup;
    freeUnits.textContent = "";
    if (!start.value || !end.value) return;
    const response = await fetch(`${itemUrl}/availability?from=${start.value}&to=${end.value}`);
    const body = await response.json();
    if (lookup !== lastLookup) return;
    freeUnits.textContent = response.ok ? `이 기간에 남은 수량: ${body.min_free}` : body.error;
  }

  async function submit(button, action) {
    button.disabled = true;
    messageBox.hidden = true;
    try {
      await action();
    } catch {
      showMessage("서버와 연결하지 못했습니다. 잠시 뒤 다시 시도하세요.");
    } finally {
      button.disabled = false;
    }
  }

  start.addEventListener("change", () => {
    end.min = start.value || start.min;
    if (end.value && end.value < end.min) end.value = end.min;
  });
  for (const input of [start, end]) {
    input.addEventListener("change", () => showFreeUnits().catch(() => {}));
  }

  form.addEventListener("submit", (event) => {
    event.preventDefault();
    submit(bookingButton, async () => {
      const { ok, body } = await sendJson("/api/bookings", {
        item_id: Number(form.dataset.item),
        start_date: start.value,
        end_date: end.value,
        quantity: Number(form.elements.quantity.value),
        purpose: form.elements.purpose.value,
      });
      if (ok) {
        window.location.assign(`/bookings/${body.id}`);
      } else {
        showMessage(body.message);
      }
    });
  });

  waitlistButton.addEventListener("click", () => {
    submit(waitlistButton, async () => {
      const period = { start_date: start.value, end_date: end.value };
      const { ok, body } = await sendJson(`${itemUrl}/waitlist`, period);
      showMessage(ok ? "신청했습니다. 빈자리가 생기면 알려 드립니다." : body.error);
    });
  });
}

const bookingForm = document.getElementById("booking-form");
if (bookingForm) setUpBookingForm(bookingForm);

for (const form of document.querySelectorAll("form[data-confirm]")) {
  form.addEventListener("submit", (event) => {
    if (!window.confirm(form.dataset.confirm)) event.preventDefault();
  });
}
