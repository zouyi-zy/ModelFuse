
(function () {
  "use strict";
  async function request(path, options) {
    var response = await fetch(path, Object.assign({
      headers: { "Accept": "application/json" },
      credentials: "same-origin"
    }, options || {}));
    var text = await response.text();
    var data = null;
    try { data = text ? JSON.parse(text) : null; } catch (_) { data = text; }
    if (!response.ok) {
      var message = data && data.error ? data.error : (typeof data === "string" ? data : response.statusText);
      throw new Error(message || ("请求失败（" + response.status + "）"));
    }
    return data;
  }
  function get(path) { return request(path); }
  function post(path, body) {
    return request(path, {
      method: "POST",
      headers: { "Accept": "application/json", "Content-Type": "application/json" },
      body: body === undefined ? "{}" : JSON.stringify(body)
    });
  }
  window.ModelFuseAPI = { get: get, post: post };
})();

