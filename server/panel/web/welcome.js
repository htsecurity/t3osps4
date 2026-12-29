// The key that every order has to bring. It is kept for this page and its port: a cookie would also
// go to the other services of the console.
localStorage.setItem("ps4-panel-orders", JSON.parse(document.getElementById("orders").textContent));
location.replace("/");
