// The code of the QR arrives in the address. Take it out of there, and out of the history.
if (location.search) history.replaceState(null, "", location.pathname);
