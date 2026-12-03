# Plain HTTP, reached only over a private network

The app serves plain HTTP and has no HTTPS of its own. The mechanic reaches it from computers on his home network, and from elsewhere through Tailscale, which he already uses to reach his NAS.

The app must never be put on the public internet. Its login is one password, and that is enough only because strangers cannot reach the login page.
