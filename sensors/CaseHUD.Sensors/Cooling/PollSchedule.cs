// Copyright (C) 2026 kewe87
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

using System;
using System.Collections.Generic;

namespace CaseHUD.Sensors.Cooling
{
    /// <summary>
    /// The notice that a game runs, sent by CaseHUD over the cooling pipe. It is a lease: unless
    /// it is repeated it lapses after LeaseMs, so a CaseHUD that ends or hangs leaves the
    /// service in normal mode. The length of the lease is fixed here, the client cannot choose it.
    /// </summary>
    internal sealed class GamingHint
    {
        public const long LeaseMs = 60000;

        private readonly Func<long> _now;
        private long _until = -1; // guarded by the lock

        private readonly object _sync = new object();

        public GamingHint(Func<long> nowMs = null)
        {
            _now = nowMs ?? (() => System.Diagnostics.Stopwatch.GetTimestamp() / (System.Diagnostics.Stopwatch.Frequency / 1000));
        }

        public void Set(bool active)
        {
            lock (_sync) _until = active ? _now() + LeaseMs : -1;
        }

        public bool Active
        {
            get
            {
                lock (_sync) return _until >= 0 && _now() < _until;
            }
        }
    }

    /// <summary>How often a hardware is read; the hardware library's types are mapped to it by the service.</summary>
    internal enum PollClass
    {
        /// <summary>Every second: everything that regulation and alarms follow, and anything unknown.</summary>
        Fast,
        /// <summary>Memory modules and power supplies.</summary>
        Slow,
        /// <summary>Drives.</summary>
        Storage,
    }

    /// <summary>
    /// How often each kind of hardware is read. What the fans, the pump and the alarms follow
    /// (processor, graphics card, mainboard with its chips, controllers, and everything not
    /// named here) is read every second. Memory modules (SPD over the SMBus), drives (SMART,
    /// which loads WMI) and power supplies change slowly and cost the most, so they are read
    /// less often, and still less while a game runs.
    /// </summary>
    internal sealed class PollSchedule
    {
        public const long FastMs = 1000;
        public const long MemoryPsuMs = 10000;
        public const long StorageMs = 30000;
        public const long MemoryPsuGamingMs = 30000;
        public const long StorageGamingMs = 120000;

        private readonly Func<long> _now;
        private readonly Func<bool> _gaming;
        private readonly Dictionary<string, long> _last = new Dictionary<string, long>(StringComparer.Ordinal);

        public PollSchedule(Func<bool> gaming, Func<long> nowMs = null)
        {
            _gaming = gaming ?? (() => false);
            _now = nowMs ?? (() => System.Diagnostics.Stopwatch.GetTimestamp() / (System.Diagnostics.Stopwatch.Frequency / 1000));
        }

        public static long IntervalMs(PollClass kind, bool gaming)
        {
            switch (kind)
            {
                case PollClass.Slow:
                    return gaming ? MemoryPsuGamingMs : MemoryPsuMs;
                case PollClass.Storage:
                    return gaming ? StorageGamingMs : StorageMs;
                default:
                    return FastMs;
            }
        }

        /// <summary>True if this hardware is to be read now; the time of the reading is noted. Never read: due.</summary>
        public bool Due(string id, PollClass kind)
        {
            long now = _now();
            long interval = IntervalMs(kind, _gaming());
            lock (_last)
            {
                long at;
                // A little slack: the loop sleeps a second and its pass takes some time itself.
                if (_last.TryGetValue(id, out at) && now - at < interval - FastMs / 2) return false;
                _last[id] = now;
                return true;
            }
        }
    }
}
