// UI navigation on the first-party Dots page only. Never enter a frame,
// read a form, submit credentials, grant permissions or take control.
(action, site, step = 0) => {
    if (window !== top || location.origin !== "https://chatgpt.com" ||
        !/^\/dots(\/|$)/.test(location.pathname)) return 0;
    const controls = [...document.querySelectorAll("button:not(:disabled),[role=button]")]
        .filter(el => el.getClientRects().length && !el.closest(
            'form,a,[aria-disabled=true],pre,code,[contenteditable=true]'));
    const label = el => (el.getAttribute("aria-label") || el.innerText || "").trim();
    const only = list => list.length === 1 ? list[0] : null;
    if (action === "browser") {
        const find = re => only(controls.filter(el => re.test(label(el))));
        // Use Dots' own panel layout so the video, pointer mapping and
        // control bar resize together. Never trigger system fullscreen.
        const expand = find(/^(Enter full view|Agrandir la vue|Passer en vue complète|Afficher en pleine page|Passer en plein écran)$/i);
        const exit = find(/^(Exit full view|Quitter la vue complète|Réduire la vue|Quitter le plein écran)$/i);
        const compact = !exit && !expand && find(/^(Full screen|Plein écran|Take control|Take over|Prendre le contrôle)$/i);
        // A sleeping computer has a heading and a wake control, but no
        // video or takeover button yet. Leave waking it to the user.
        const computer = only([...document.querySelectorAll("main aside")].filter(el =>
            el.getClientRects().length && /^(.{1,80}[’']s (cloud )?computer|ordinateur (de |d[’']).{1,80})$/im.test(el.innerText)
        ));
        const panel = (exit || expand || compact)?.closest("aside") || computer;
        if (panel && (panel === computer || panel.querySelector("video,canvas"))) {
            if (expand || exit) panel.removeAttribute("data-jasette-compact");
            if (expand && !exit) {
                if (expand.dataset.jasetteOpening !== "1") {
                    expand.dataset.jasetteOpening = "1";
                    expand.click();
                    setTimeout(() => delete expand.dataset.jasetteOpening, 3000);
                }
                return 3;
            }
            // Keep the native exit button. Returning to the conversation
            // automatically restores the original layout and sidebar.
            panel.setAttribute("data-jasette-computer", "");
            if (!exit) {
                // Mark the panel itself so a video swap on wake won't undo the layout.
                panel.setAttribute("data-jasette-compact", "");
            } else if (!exit.hasAttribute("data-jasette-exit")) {
                exit.setAttribute("data-jasette-exit", "");
                // Dots reuses the button when toggling via click or shortcut.
                const initialLabel = label(exit);
                const observer = new MutationObserver(() => {
                    if (label(exit) === initialLabel) return;
                    exit.removeAttribute("data-jasette-exit");
                    observer.disconnect();
                });
                observer.observe(exit, { attributes: true, attributeFilter: ["aria-label"],
                    childList: true, characterData: true, subtree: true });
            }
            const sidebar = document.querySelector("body > :not(main) aside:not(main aside)");
            if (sidebar && !sidebar.contains(panel) && sidebar.querySelector("nav,button")) {
                sidebar.setAttribute("data-jasette-sidebar", "");
            }
            const chat = find(/^(Expand floating chat|Agrandir le clavardage flottant|Développer la discussion flottante)$/i);
            if (chat) {
                const box = chat.closest("header")?.parentElement?.parentElement;
                const floating = box?.matches("div") &&
                    !box.contains(panel) && !box.querySelector("video,canvas,aside,main,[role=dialog]");
                (floating ? box : chat).setAttribute("data-jasette-chat", "");
            }
            if (!document.getElementById("jasette-computer-style")) {
                const style = document.createElement("style");
                style.id = "jasette-computer-style";
                style.textContent = `
                    body:has([data-jasette-computer] [data-jasette-exit], [data-jasette-computer][data-jasette-compact]) :is([data-jasette-sidebar],[data-jasette-chat]) {
                        display: none !important;
                    }
                    [data-jasette-computer]:has([data-jasette-exit]), [data-jasette-computer][data-jasette-compact] {
                        width: 100% !important;
                        max-width: none !important;
                    }
                `;
                document.head.appendChild(style);
            }
            // Allow the native expand button to mount after the heading.
            if (!exit && !compact && !panel.querySelector("video,canvas") &&
                !/click to wake|browser is sleeping|réveiller|en veille/i.test(panel.innerText)) return 3;
            return 4;
        }
        if (!panel && compact && document.querySelector("video,canvas")) return 4;
        const profile = find(/^(Open .+[’']s profile|Ouvrir le profil (de |d[’']).+)$/i);
        const devices = find(/^(Devices|Computers|Appareils|Ordinateurs)$/i);
        const view = only(controls.filter(el => {
            if (!/^(View|Voir|Afficher)$/i.test(label(el))) return false;
            const row = el.parentElement?.parentElement?.parentElement;
            return row && row.innerText.length < 200 &&
                /([’']s (cloud )?computer|ordinateur (de |d[’'])|cloud computer)/i.test(row.innerText);
        }));
        if (view && step < 3) { view.click(); return 3; }
        if (devices && step < 2 &&
            find(/^(Close .+[’']s profile|Fermer le profil (de |d[’']).+)$/i)) {
            devices.click();
            return 2;
        }
        if (profile && step === 0) { profile.click(); return 1; }
        return step;
    }
    if (action !== "login") return 0;
    const labels = /^(Enter login|Saisir les identifiants|Entrer les identifiants|Saisir les informations de connexion|Entrer les informations de connexion)$/i;
    const matches = [];
    for (const el of controls) {
        if (el.closest("[role=dialog]")) continue;
        const signIn = /^(Sign in|Se connecter)$/i.test(el.innerText.trim());
        if (!labels.test(el.innerText.trim()) && !signIn) continue;
        if (signIn && (el.tagName!=="BUTTON" || el.type!=="button" || el.form)) continue;
        let card = el.parentElement;
        for (let i=0; i<4 && card; ++i,card=card.parentElement) {
            if (card.querySelector("input,textarea,form,iframe") || card.childElementCount > 8) break;
            if (![...card.querySelectorAll("span,div,p,small")].some(d =>
                d.childElementCount===0 && d.innerText.trim()===site)) continue;
            if (signIn && (card.querySelectorAll("button").length!==1 ||
                !card.querySelector("img") || !card.innerText.split("\n").some(line =>
                    /^(Sign in to |Se connecter à )/i.test(line.trim())))) continue;
            matches.push(el);
            break;
        }
    }
    if (matches.length!==1) return 0;
    const button=matches[0];
    button.scrollIntoView({block:"center"});
    button.click();
    return 4;
}
