on run argv
	set profilePath to item 1 of argv
	tell application "System Events"
		repeat 50 times
			if exists (first application process whose bundle identifier is "com.wireguard.macos") then
				set wireGuard to first application process whose bundle identifier is "com.wireguard.macos"
				if (exists window 1 of wireGuard) or (exists menu bar item 1 of menu bar 2 of wireGuard) then exit repeat
			end if
			delay 0.1
		end repeat

		tell wireGuard
			if exists window 1 then
				set frontmost to true
				if exists sheet 1 of window 1 then error "Une boîte de dialogue est déjà ouverte."
				keystroke "o" using command down
			else
				-- WireGuard may be running only in the macOS menu bar.
				set statusItem to menu bar item 1 of menu bar 2
				click statusItem
				click (first menu item of menu 1 of statusItem whose name begins with "Import")
			end if
			repeat 30 times
				if exists sheet 1 of window 1 then exit repeat
				delay 0.1
			end repeat
			if not frontmost or not (exists sheet 1 of window 1) then error "Fenêtre d’import indisponible."

			keystroke "g" using {command down, shift down}
			repeat 30 times
				set pathField to value of attribute "AXFocusedUIElement"
				if role of pathField is in {"AXTextField", "AXComboBox"} then exit repeat
				delay 0.1
			end repeat
			if not frontmost or role of pathField is not in {"AXTextField", "AXComboBox"} then error "Champ de chemin indisponible."

			keystroke "a" using command down
			keystroke profilePath
			delay 0.3
			-- Return navigates to the file in Go to Folder. The Import button is left to the user.
			if frontmost and (value of pathField as text) is profilePath then
				key code 36
			else
				error "Impossible de saisir le chemin du profil."
			end if
		end tell
	end tell
end run
