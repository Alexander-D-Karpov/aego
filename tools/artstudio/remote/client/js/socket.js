(() => {
  "use strict";
  window.AegoRemote = window.AegoRemote || {};

  // The command queue has one request in flight. A reconnect resends the
  // caller's unchanged JSON so the host can return its stored acknowledgement.
  window.AegoRemote.createCommandSocket = function (session) {
    let socket = null, ready = null, pending = null;
    function connect() {
      if (ready) return ready;
      const url = new URL("/api/art/socket", location.href);
      url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
      const current = new WebSocket(url);
      socket = current;
      ready = new Promise((resolve, reject) => {
        const timer = setTimeout(() => current.close(), 5000);
        current.onopen = () => current.send(JSON.stringify({sessionId: session()}));
        current.onmessage = event => {
          let message;
          try { message = JSON.parse(event.data); } catch { current.close(); return; }
          if (message.ready) { clearTimeout(timer); resolve(current); }
          else if (pending && pending.id === message.commandId) {
            const done = pending;
            pending = null;
            done.resolve(message);
          }
        };
        current.onclose = () => {
          clearTimeout(timer);
          if (current === socket) {
            socket = null;
            ready = null;
            if (pending) { pending.reject(new Error("Art connection closed")); pending = null; }
          }
          reject(new Error("Art connection closed"));
        };
      });
      return ready;
    }
    window.addEventListener("pagehide", () => socket?.close());
    return async function send(payload) {
      const current = await connect();
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => current.close(), 15000);
        pending = {
          id: JSON.parse(payload).commandId,
          resolve: value => {clearTimeout(timer); resolve(value);},
          reject: err => {clearTimeout(timer); reject(err);}
        };
        try { current.send(payload); } catch (err) {
          pending.reject(err);
          pending = null;
          current.close();
        }
      });
    };
  };
})();
