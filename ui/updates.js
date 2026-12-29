(function () {
    'use strict';
    const notice = $('#updateNotice');
    const check = $('#checkUpdates');
    const install = $('#installUpdate');
    const dismiss = $('#dismissUpdate');
    const releases = $('#openReleases');
    const packageVersion = /^\d+\.\d+\.\d+-\d+$/;
    let offeredVersion;

    if(embeddedPort)return;
    const labels = {
        authError: t("Sign in to DSM as an administrator and refresh the page."),
        updateDisabled: t("Enable updates over SSH"),
        updateUnverified: t("Update rejected. The release signature or package could not be verified."),
        updateFailed: t("Installation failed. Check Package Center."),
        updateUnavailable: t("Could not check for updates. Try again later."),
        updateInstalling: t("Updating USB LAN\u2026"),
        updateUnknown: t("Check the installed version in Package Center."),
        checkingUpdates: t("Checking for updates\u2026"),
        updateAvailable: t("USB LAN update available"),
        updateWarning: t("USB LAN will restart. The driver will keep running."),
        updateCurrent: t("USB LAN is up to date."),
        activationFailed: t("Run activation again over SSH"),
        unsaved: t("Save or revert adapter changes first."),
        check: t("Check for updates"),
        install: t("Install update"),
        releases: t("Releases"),
        close: t("Dismiss"),
    };
    labels.updateDisabled += ' · sudo /var/packages/USBLan/scripts/enable-updates';
    check.title = labels.check;
    install.textContent = labels.install;
    releases.textContent = labels.releases;
    dismiss.title = labels.close;

    async function requestUpdate(action, version) {
        const response = await adapterRequest('update-'+action, {}, {version}, AbortSignal.timeout(action === 'status' ? 10000 : 45000));
        if(response.result?.Error === 'Sign in to DSM as an administrator and refresh the page.') return {State:'auth'};
        const reply = response.result?.Update;
        if(reply == null) throw new Error('offline');
        if(packageVersion.test(reply.Current)) $('#appVersion').textContent = 'v' + reply.Current;
        return reply;
    }

    function show(title, detail='', state='') {
        $('#updateTitle').textContent = title;
        $('#updateDetail').textContent = detail;
        install.hidden = state !== 'available';
        releases.hidden = state !== 'disabled' && state !== 'error';
        dismiss.hidden = state === 'busy';
        notice.classList.toggle('warning',state === 'error');
        notice.hidden = false;
        $('main').scrollTop = 0;
    }

    function showError(state) {
        if (state === 'auth') show(labels.authError);
        else if (state === 'disabled') show(labels.updateDisabled,'','disabled');
        else if (state === 'unverified') show(labels.updateUnverified,'','error');
        else if (state === 'activation_failed') show(labels.activationFailed,'sudo /var/packages/USBLan/scripts/activate','error');
        else if (state === 'failed') show(labels.updateFailed,'','error');
        else show(labels.updateUnavailable,'','error');
    }

    async function waitForInstall(target) {
        show(labels.updateInstalling,'','busy');
        const deadline = Date.now() + 5 * 60 * 1000;
        while (Date.now() < deadline) {
            await new Promise(resolve => setTimeout(resolve,3000));
            let reply;
            try {
                reply = await requestUpdate('status');
            } catch {
                // Пока DSM перезапускает пакет, CGI может быть временно недоступен.
                continue;
            }
            if (reply.State === 'auth') return showError('auth');
            if (target && reply.Latest && reply.Latest !== target) continue;
            const installed = reply.State === 'installed' || (reply.State === 'idle' && reply.Current === target);
            if (installed && packageVersion.test(reply.Current) && (target == null || reply.Current === target)) {
                const url = new URL(location.href);
                url.searchParams.set('v',reply.Current);
                location.replace(url);
                return;
            }
            if (['failed','unverified','activation_failed'].includes(reply.State)) return showError(reply.State);
        }
        show(labels.updateUnknown,'','error');
    }

    async function checkUpdates(manual) {
        if (check.disabled) return;
        const showFailure = manual || (notice.hidden === false && install.hidden === false);
        check.disabled = true;
        install.disabled = true;
        if (manual) show(labels.checkingUpdates,'','busy');
        try {
            const reply = await requestUpdate('check');
            if (reply.State === 'installing') {
                document.body.inert = true;
                await waitForInstall(reply.Latest || null);
            } else if (reply.State === 'available' && packageVersion.test(reply.Latest)) {
                offeredVersion = reply.Latest;
                const title = labels.updateAvailable + ' · ' + offeredVersion;
                if (reply.Ready === true) show(title,labels.updateWarning,'available');
                else show(title,labels.updateDisabled,'disabled');
            } else if (reply.State === 'current') {
                if (manual) show(labels.updateCurrent,reply.Ready ? '' : labels.updateDisabled,reply.Ready ? '' : 'disabled');
                else notice.hidden = true;
            } else if (showFailure) showError(reply.State);
        } catch {
            if (showFailure) showError('unavailable');
        } finally {
            document.body.inert = false;
            check.disabled = false;
            install.disabled = false;
        }
    }

    install.addEventListener('click',async () => {
        if (check.disabled || install.hidden || packageVersion.test(offeredVersion) === false) return;
        if(busy || pendingUntil || (state && Object.keys(changes()).length)){
            return show(labels.unsaved,labels.updateWarning,'available');
        }
        check.disabled = true;
        document.body.inert = true;
        show(labels.updateInstalling,'','busy');
        try {
            // Если ответ потерялся, проверяем статус. Команду установки повторно не отправляем.
            const reply = await requestUpdate('install',offeredVersion).catch(() => null);
            if (reply == null || reply.State === 'installing') await waitForInstall(offeredVersion);
            else showError(reply.State);
        } finally {
            document.body.inert = false;
            check.disabled = false;
        }
    });
    dismiss.addEventListener('click',() => {notice.hidden = true;});
    check.addEventListener('click',() => checkUpdates(true));
    checkUpdates(false);
    setInterval(() => checkUpdates(false),6 * 60 * 60 * 1000);
})();
