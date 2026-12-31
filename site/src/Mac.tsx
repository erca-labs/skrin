import { BatteryFull, Search, SlidersHorizontal, Wifi } from 'lucide-react';

import { Mark } from './Mark';
import menu from './pictures/mac.webp';

/** The top of a Mac's screen. The menu that hangs from the menu bar is a screenshot of the app. */
export function Mac() {
    return (
        <div className="screen">
            <div className="menubar" aria-hidden="true">
                <b>Finder</b>
                {['File', 'Edit', 'View', 'Go', 'Window', 'Help'].map((name) => (
                    <span key={name}>{name}</span>
                ))}
                <span className="open">
                    <Mark plain />
                </span>
                <div className="status">
                    <BatteryFull />
                    <Wifi />
                    <Search />
                    <SlidersHorizontal />
                    <span>Tue 29 Dec</span>
                    <span>16:30</span>
                </div>
            </div>
            <img
                className="menu"
                src={menu}
                width="598"
                height="635"
                alt="Skrin in the menu bar of a Mac: everything is synced, with the folders Desktop, Documents, Downloads, Screenshots and Familj"
                loading="lazy"
            />
        </div>
    );
}
