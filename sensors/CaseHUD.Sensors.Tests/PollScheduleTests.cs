// Copyright (C) 2026 kewe87
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

using System.Collections.Generic;
using System.Linq;
using CaseHUD.Sensors.Cooling;
using CaseHUD.Sensors.Smbus;
using Xunit;
using static CaseHUD.Sensors.Tests.Frames;

namespace CaseHUD.Sensors.Tests
{
    public class PollScheduleTests
    {
        // Passes of one second each; returns the passes (0-based) at which the hardware was read.
        private static List<int> Reads(PollClass kind, int seconds, System.Func<int, bool> gaming = null)
        {
            long now = 0;
            int pass = 0;
            var sched = new PollSchedule(() => gaming != null && gaming(pass), () => now);
            var read = new List<int>();
            for (; pass < seconds; pass++)
            {
                if (sched.Due("hw", kind)) read.Add(pass);
                now += 1000;
            }
            return read;
        }

        [Fact]
        public void ControlRelevantHardwareIsReadEverySecond()
        {
            Assert.Equal(Enumerable.Range(0, 60), Reads(PollClass.Fast, 60));
            Assert.Equal(Enumerable.Range(0, 60), Reads(PollClass.Fast, 60, p => true));
        }

        [Fact]
        public void SlowHardwareIsReadFirstAtOnceThenByInterval()
        {
            Assert.Equal(new[] { 0, 10, 20, 30, 40, 50 }, Reads(PollClass.Slow, 60));
            Assert.Equal(new[] { 0, 30 }, Reads(PollClass.Storage, 60));
        }

        [Fact]
        public void GamingSlowsThemDown()
        {
            Assert.Equal(new[] { 0, 30, 60 }, Reads(PollClass.Slow, 70, p => true));
            Assert.Equal(new[] { 0, 120 }, Reads(PollClass.Storage, 130, p => true));
        }

        [Fact]
        public void EndOfGamingReturnsToNormalIntervals()
        {
            // Gaming for the first 40 s: reads at 0 and 30, then every 10 s counted from the last read.
            Assert.Equal(new[] { 0, 30, 40, 50 }, Reads(PollClass.Slow, 60, p => p < 40));
        }

        [Fact]
        public void HardwareHasItsOwnClock()
        {
            long now = 0;
            var sched = new PollSchedule(null, () => now);
            Assert.True(sched.Due("a", PollClass.Storage));
            Assert.True(sched.Due("b", PollClass.Storage));
            now = 5000;
            Assert.False(sched.Due("a", PollClass.Storage));
        }

        [Fact]
        public void TheLeaseLapses()
        {
            long now = 0;
            var hint = new GamingHint(() => now);
            Assert.False(hint.Active);
            hint.Set(true);
            now = GamingHint.LeaseMs - 1;
            Assert.True(hint.Active);
            now = GamingHint.LeaseMs;
            Assert.False(hint.Active);
            hint.Set(true);
            hint.Set(false);
            Assert.False(hint.Active);
            Assert.True(GamingHint.LeaseMs <= 60000);
        }

        private static List<string> Serve(GamingHint hint, params string[] requests)
        {
            var ports = new List<string>();
            var s = new ScriptedStream(Frames_(requests));
            var holds = new ControlHolds(new NoPorts(), x => { });
            new CoolingConnection(holds, new DenyLog(x => ports.Add(x)), _ => true, null, null, hint).Serve(s);
            return s.Responses().ToList();
        }

        private sealed class NoPorts : IControlPorts
        {
            public bool Set(string key, int percent) => throw new System.InvalidOperationException("nothing is written");
            public bool Release(string key) => true;
        }

        private const string Ok = "{\"ok\":true,\"reads\":[]}";
        private const string Denied = "{\"ok\":false,\"error\":\"denied\"}";

        [Fact]
        public void PipeNoticeSetsAndClearsTheLease()
        {
            long now = 0;
            var hint = new GamingHint(() => now);
            Assert.Equal(new[] { Ok }, Serve(hint, "{\"v\":1,\"type\":\"gaming\",\"active\":true}"));
            Assert.True(hint.Active);
            Assert.Equal(new[] { Ok }, Serve(hint, "{\"v\":1,\"type\":\"gaming\",\"active\":false}"));
            Assert.False(hint.Active);
        }

        [Theory]
        [InlineData("{\"v\":1,\"type\":\"gaming\"}")]
        [InlineData("{\"v\":1,\"type\":\"gaming\",\"active\":1}")]
        [InlineData("{\"v\":2,\"type\":\"gaming\",\"active\":true}")]
        [InlineData("{\"v\":1,\"type\":\"gaming\",\"active\":true,\"lease\":9999}")]
        public void InvalidNoticeChangesNothing(string request)
        {
            var hint = new GamingHint();
            Assert.Equal(new[] { Denied }, Serve(hint, request));
            Assert.False(hint.Active);
        }
    }
}
